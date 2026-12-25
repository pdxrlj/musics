package ui

// 终端高清图像层：把专辑封面按终端能力渲染成「像素级」画面。
//
// 普通终端使用 Bubble Tea v2 自带的 View.Images（Kitty / iTerm2 / Sixel），不支持
// 图形协议的终端退回 24 位色「象限块」（每字符格 2×2 子像素）；没有封面图或关闭
// 封面时显示按来源生成的字符封面。
//
// Windows 上的 WezTerm 经 ConPTY 转发时，iTerm2 内联图在光标隐藏（DECTCEM 关闭）
// 期间发出的光标定位会被 ConPTY 丢掉，图片会画到错误位置。Bubble Tea v2 渲染器
// 每帧都会隐藏光标，因此这里为 WezTerm 保留一条专门的 iTerm2 输出通道：由
// OutputWriter 在每帧文本写完后，显示光标、按绝对坐标发图、再隐藏光标。
//
// Windows Terminal（PowerShell 的默认宿主）从 1.22 起支持 Sixel，它只设置
// WT_SESSION 环境变量、不设置 TERM_PROGRAM。Sixel 的光标保存/恢复与重绘由
// Bubble Tea v2 的 View.Images 渲染器负责（见 image_render.go 的 overlaySeq），
// 不再手写发图序列。

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"os"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type imageProtocol int

const (
	imgQuadrant imageProtocol = iota // 24 位色象限块（2×2 子像素/字符格），通用兜底
	imgKitty                         // Kitty 图形协议（kitty / Ghostty）
	imgIterm                         // iTerm2 内联图协议（WezTerm / iTerm2）
	imgSixel                         // Sixel 图形协议（Windows Terminal / foot / xterm 等）
	imgOff                           // 不加载真实封面
)

func (p imageProtocol) String() string {
	switch p {
	case imgKitty:
		return "kitty"
	case imgIterm:
		return "iterm2"
	case imgSixel:
		return "sixel"
	case imgOff:
		return "off"
	default:
		return "quadrant"
	}
}

// label 返回帮助面板里展示的中文协议名称。
func (p imageProtocol) label() string {
	switch p {
	case imgKitty:
		return "Kitty 图形协议（高清）"
	case imgIterm:
		return "iTerm2 内联图协议（高清）"
	case imgSixel:
		return "Sixel 图形协议（高清）"
	case imgOff:
		return "关闭（只用字符封面）"
	default:
		return "24 位象限块"
	}
}

// detectImageProtocol 只读环境变量，不向终端发任何探测序列（避免和 Bubble Tea 抢 stdin）。
func detectImageProtocol() imageProtocol {
	term := strings.ToLower(os.Getenv("TERM"))
	prog := strings.ToLower(os.Getenv("TERM_PROGRAM"))

	// tmux / screen 里没有做 passthrough，图形序列会被吞掉或显示成乱码。
	if os.Getenv("TMUX") != "" || strings.HasPrefix(term, "screen") {
		return imgQuadrant
	}
	// Windows Terminal（Windows 11 的默认终端宿主）从 1.22 起支持 Sixel，
	// 它只设置 WT_SESSION，不设置 TERM_PROGRAM。更老的 Windows Terminal 会忽略
	// Sixel 序列，只能升级终端，或用 --image quadrant 强制退回象限块。
	if os.Getenv("WT_SESSION") != "" {
		return imgSixel
	}
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "",
		strings.Contains(term, "kitty"),
		os.Getenv("GHOSTTY_RESOURCES_DIR") != "",
		prog == "ghostty":
		return imgKitty
	case prog == "iterm.app", prog == "iterm2",
		prog == "wezterm", os.Getenv("WEZTERM_EXECUTABLE") != "":
		return imgIterm
	}
	return imgQuadrant
}

// parseImageMode 解析 --image / MUSIC_TUI_IMAGE 的取值；auto 或空串走自动探测。
func parseImageMode(mode string) imageProtocol {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "kitty":
		return imgKitty
	case "iterm", "iterm2", "inline":
		return imgIterm
	case "sixel":
		return imgSixel
	case "quadrant", "blocks", "halfblock", "halfblocks":
		return imgQuadrant
	case "off", "none":
		return imgOff
	}
	return detectImageProtocol()
}

// SetImageMode 设置封面渲染协议：auto / kitty / iterm2 / sixel / quadrant / off。
func (a *App) SetImageMode(mode string) {
	a.imgProto = parseImageMode(mode)
	a.artReqs = a.artReqs[:0]
	a.frameImages = a.frameImages[:0]
	a.itermB64 = nil
	a.setOverlaySeq("")
}

// isWezTerm 判断当前是否运行在 WezTerm 中（auto 与显式 --image iterm2 都适用）。
func isWezTerm() bool {
	return strings.EqualFold(os.Getenv("TERM_PROGRAM"), "wezterm") ||
		os.Getenv("WEZTERM_EXECUTABLE") != ""
}

// conptyIterm 判断是否需要走 WezTerm/ConPTY 的 iTerm2 专用发图通道。
func (a *App) conptyIterm() bool {
	return a.imgProto == imgIterm && runtime.GOOS == "windows" && isWezTerm()
}

// setOverlaySeq 更新给 OutputWriter 追加的封面序列（writer 与 View 共享）。
func (a *App) setOverlaySeq(seq string) {
	a.overlayMu.Lock()
	a.overlaySeq = seq
	a.overlayMu.Unlock()
}

// ImageOptions 返回需要传给 Bubble Tea 的图像协议选项。
// Kitty / iTerm2 / Sixel 显式指定，避免 v2 自动探测在部分终端里退化成半块
// 字符；其余协议走本包自己的象限块或字符封面，不启用 View.Images。
func (a *App) ImageOptions() []tea.ProgramOption {
	if a.coverOff || a.conptyIterm() {
		return nil
	}
	switch a.imgProto {
	case imgKitty:
		return []tea.ProgramOption{tea.WithImageProtocol(tea.ImageProtocolKitty)}
	case imgIterm:
		return []tea.ProgramOption{tea.WithImageProtocol(tea.ImageProtocolITerm2)}
	case imgSixel:
		return []tea.ProgramOption{tea.WithImageProtocol(tea.ImageProtocolSixel)}
	}
	return nil
}

// overlayArt 判断当前协议是否使用「占位 + 帧尾发图」的覆盖式渲染（Kitty / iTerm2 / Sixel）。
func (a *App) overlayArt() bool {
	return a.imgProto == imgKitty || a.imgProto == imgIterm || a.imgProto == imgSixel
}

// ---- 象限块渲染 ----

// px 是浮点 RGB，方便求均值。
type px struct{ r, g, b float64 }

func (p px) add(q px) px        { return px{p.r + q.r, p.g + q.g, p.b + q.b} }
func (p px) scale(k float64) px { return px{p.r * k, p.g * k, p.b * k} }

func (p px) dist2(q px) float64 {
	dr, dg, db := p.r-q.r, p.g-q.g, p.b-q.b
	return dr*dr + dg*dg + db*db
}

func (p px) byteRGB() (uint8, uint8, uint8) {
	return roundByte(p.r), roundByte(p.g), roundByte(p.b)
}

// 象限位掩码：bit0=左上 bit1=右上 bit2=左下 bit3=右下。
const (
	qTL = 1 << 0
	qTR = 1 << 1
	qBL = 1 << 2
	qBR = 1 << 3
)

// quadShapes 是「前景色覆盖哪些象限」到方块字符的映射。
// 不在表里的掩码（全空 / 全满）用空格加背景色表示。
var quadShapes = []struct {
	mask  uint8
	glyph rune
}{
	{qTL, '▘'}, {qTR, '▝'}, {qBL, '▖'}, {qBR, '▗'},
	{qTL | qTR, '▀'}, {qBL | qBR, '▄'}, {qTL | qBL, '▌'}, {qTR | qBR, '▐'},
	{qTL | qBR, '▚'}, {qTR | qBL, '▞'},
	{qTL | qBL | qBR, '▙'}, {qTL | qTR | qBL, '▛'}, {qTL | qTR | qBR, '▜'}, {qTR | qBL | qBR, '▟'},
}

// sampleQuad 把图片按 2×2 子像素采样到 cols×rows 个字符格，
// 返回长度 cols*rows*4 的像素（每格依次为左上、右上、左下、右下）。
func sampleQuad(img image.Image, cols, rows int) []px {
	out := make([]px, cols*rows*4)
	if img == nil || cols < 1 || rows < 1 {
		return out
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return out
	}
	pw, ph := cols*2, rows*2
	for sy := 0; sy < ph; sy++ {
		y0 := b.Min.Y + sy*sh/ph
		y1 := b.Min.Y + (sy+1)*sh/ph
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for sx := 0; sx < pw; sx++ {
			x0 := b.Min.X + sx*sw/pw
			x1 := b.Min.X + (sx+1)*sw/pw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, n uint64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					pr, pg, pb, _ := img.At(x, y).RGBA()
					r += uint64(pr)
					g += uint64(pg)
					bl += uint64(pb)
					n++
				}
			}
			if n == 0 {
				continue
			}
			cell := (sy/2)*cols + sx/2
			sub := (sy%2)*2 + sx%2 // 0=左上 1=右上 2=左下 3=右下
			out[cell*4+sub] = px{
				r: float64(r / n >> 8),
				g: float64(g / n >> 8),
				b: float64(bl / n >> 8),
			}
		}
	}
	return out
}

// quadCell 为 4 个子像素挑选误差最小的双色分割，返回字符、前景与背景色。
func quadCell(p [4]px) (glyph rune, fg, bg px) {
	// 候选 0：整格同色，用空格 + 背景色。
	var mean px
	for _, v := range p {
		mean = mean.add(v)
	}
	mean = mean.scale(0.25)
	bestErr := 0.0
	for _, v := range p {
		bestErr += v.dist2(mean)
	}
	bestGlyph, bestFg, bestBg := ' ', mean, mean

	for _, shape := range quadShapes {
		var in, out px
		var nin, nout float64
		for i := 0; i < 4; i++ {
			if shape.mask&(1<<uint(i)) != 0 {
				in = in.add(p[i])
				nin++
			} else {
				out = out.add(p[i])
				nout++
			}
		}
		fgC := in.scale(1 / nin)
		bgC := out.scale(1 / nout)
		err := 0.0
		for i := 0; i < 4; i++ {
			if shape.mask&(1<<uint(i)) != 0 {
				err += p[i].dist2(fgC)
			} else {
				err += p[i].dist2(bgC)
			}
		}
		if err < bestErr {
			bestErr, bestGlyph, bestFg, bestBg = err, shape.glyph, fgC, bgC
		}
	}
	return bestGlyph, bestFg, bestBg
}

// renderQuadrant 把图片渲染成 cols×rows 的字符行（每行显示宽度恰为 cols）。
// 每个字符格对应 2×2 像素，在 24 位色终端上比半块字符清晰一倍。
func renderQuadrant(img image.Image, cols, rows int) []string {
	if img == nil || cols < 1 || rows < 1 {
		return nil
	}
	pix := sampleQuad(img, cols, rows)
	lines := make([]string, 0, rows)
	for row := 0; row < rows; row++ {
		var sb strings.Builder
		sb.Grow(cols * 32)
		var lastFg, lastBg px
		haveFg, haveBg := false, false
		for col := 0; col < cols; col++ {
			base := (row*cols + col) * 4
			var cell [4]px
			copy(cell[:], pix[base:base+4])
			glyph, fg, bg := quadCell(cell)
			if glyph == ' ' {
				if !haveBg || bg != lastBg {
					fmtRGB(&sb, 48, bg)
					lastBg, haveBg = bg, true
				}
				sb.WriteByte(' ')
				continue
			}
			if !haveFg || fg != lastFg {
				fmtRGB(&sb, 38, fg)
				lastFg, haveFg = fg, true
			}
			if !haveBg || bg != lastBg {
				fmtRGB(&sb, 48, bg)
				lastBg, haveBg = bg, true
			}
			sb.WriteRune(glyph)
		}
		sb.WriteString("\x1b[0m")
		lines = append(lines, sb.String())
	}
	return lines
}

func fmtRGB(sb *strings.Builder, kind int, c px) {
	r, g, b := c.byteRGB()
	sb.WriteString("\x1b[")
	sb.WriteString(itoa(kind))
	sb.WriteString(";2;")
	sb.WriteString(itoa(int(r)))
	sb.WriteByte(';')
	sb.WriteString(itoa(int(g)))
	sb.WriteByte(';')
	sb.WriteString(itoa(int(b)))
	sb.WriteByte('m')
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [4]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// resizeRGBA 用区域平均把图片缩到 w×h，避免最近邻采样的锯齿。
func resizeRGBA(img image.Image, w, h int) *image.RGBA {
	if img == nil || w < 1 || h < 1 {
		return nil
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0 := b.Min.Y + y*sh/h
		y1 := b.Min.Y + (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0 := b.Min.X + x*sw/w
			x1 := b.Min.X + (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, pa := img.At(sx, sy).RGBA()
					r += uint64(pr)
					g += uint64(pg)
					bl += uint64(pb)
					a += uint64(pa)
					n++
				}
			}
			if n == 0 {
				continue
			}
			off := dst.PixOffset(x, y)
			dst.Pix[off+0] = uint8(r / n >> 8)
			dst.Pix[off+1] = uint8(g / n >> 8)
			dst.Pix[off+2] = uint8(bl / n >> 8)
			dst.Pix[off+3] = uint8(a / n >> 8)
		}
	}
	return dst
}

// ---- Kitty 图形协议 ----

// 图像占位哨兵：用 C0 控制字符编码（SO + 数字控制码 + SI），ansi.StringWidth 为 0，
// 不占显示宽度，也不会被 padStyled/ansi.Truncate 当成普通文字截掉。
// 整帧拼好后由 applyArtOverlay 去掉，并在帧尾按绝对坐标发送 Kitty 序列。
const (
	artSentinelStart = 0x0e // SO
	artSentinelEnd   = 0x0f // SI
	artDigitBase     = 0x10 // 0x10..0x19 依次表示数字 0..9
)

// artSentinel 返回第 i 个图像请求的占位哨兵。
func artSentinel(i int) string {
	if i < 0 {
		i = 0
	}
	var b strings.Builder
	b.WriteByte(artSentinelStart)
	for _, d := range itoa(i) {
		b.WriteByte(byte(artDigitBase + int(d-'0')))
	}
	b.WriteByte(artSentinelEnd)
	return b.String()
}

// parseArtSentinel 从 line[start] 解析一个哨兵，返回请求序号与结束后的位置。
func parseArtSentinel(line string, start int) (idx, next int, ok bool) {
	if start >= len(line) || line[start] != artSentinelStart {
		return 0, start, false
	}
	p := start + 1
	val := 0
	digits := 0
	for p < len(line) && line[p] >= artDigitBase && line[p] <= artDigitBase+9 {
		val = val*10 + int(line[p]-artDigitBase)
		digits++
		p++
	}
	if digits == 0 || p >= len(line) || line[p] != artSentinelEnd {
		return 0, start, false
	}
	return val, p + 1, true
}

// stripArtLine 去掉一行里的所有图像哨兵，并对每个哨兵回调其列坐标、行号与请求序号。
func stripArtLine(line string, y int, cb func(x, y, reqIdx int)) string {
	if strings.IndexByte(line, artSentinelStart) < 0 {
		return line
	}
	var out strings.Builder
	out.Grow(len(line))
	x := 0
	pos := 0
	for pos < len(line) {
		i := strings.IndexByte(line[pos:], artSentinelStart)
		if i < 0 {
			out.WriteString(line[pos:])
			break
		}
		start := pos + i
		seg := line[pos:start]
		out.WriteString(seg)
		x += styledWidth(seg)
		idx, next, ok := parseArtSentinel(line, start)
		if !ok {
			out.WriteByte(artSentinelStart)
			pos = start + 1
			continue
		}
		if cb != nil {
			cb(x, y, idx)
		}
		pos = next
	}
	return out.String()
}

// ---- 封面块（发光边框 + 高清内容） ----

// artWidthFor 返回高度为 h 行的封面块宽度，使内部像素接近正方形。
// 终端字符格大约 1:2（宽:高），含圆角边框时需满足 w-2 ≈ 2*(h-2)。
func artWidthFor(h int) int {
	w := 2*h - 2
	if w < 9 {
		w = 9
	}
	return w
}

// artRequest 是本帧请求绘制的一张图：key、占用列/行数。
type artRequest struct {
	key        string
	cols, rows int
}

// requestArt 登记一次图像绘制请求，返回要埋进占位行的哨兵。
func (a *App) requestArt(key string, cols, rows int) string {
	idx := len(a.artReqs)
	a.artReqs = append(a.artReqs, artRequest{key: key, cols: cols, rows: rows})
	return artSentinel(idx)
}

// artBlock 返回 w×h 的封面块（含圆角边框），每行显示宽度恰为 w。
// 有真实封面图时按当前协议渲染，否则退回按来源生成的图样。
func (a *App) artBlock(key, sourceID string, w, h int) []string {
	if w < 9 {
		w = 9
	}
	if h < 5 {
		h = 5
	}
	img := a.coverImages[key]
	if a.coverOff || img == nil || a.imgProto == imgOff {
		if img == nil {
			a.noteCoverWant(key)
		}
		return cover(sourceID, w, h)
	}
	if a.overlayArt() {
		// 登记本帧请求，整帧写完后由 applyArtOverlay 在原位发图。
		sentinel := a.requestArt(key, w-2, h-2)
		return overlayArtFrame(img, w, h, sentinel)
	}
	return quadrantArtFrame(img, w, h)
}

// overlayThumb 生成覆盖式图像协议下的缩略图占位块：整块留白，左上角埋哨兵。
func (a *App) overlayThumb(key string, w, h int) []string {
	sentinel := a.requestArt(key, w, h)
	lines := make([]string, h)
	lines[0] = sentinel + spaces(w)
	for i := 1; i < h; i++ {
		lines[i] = spaces(w)
	}
	return lines
}

// quadrantArtFrame 用象限块渲染封面内容，外圈是从封面取色的渐变圆角边框。
func quadrantArtFrame(img image.Image, w, h int) []string {
	innerW, innerH := w-2, h-2
	rows := renderQuadrant(img, innerW, innerH)
	if len(rows) != innerH {
		return nil
	}
	c1, c2 := frameColors(img)
	lines := make([]string, 0, h)
	lines = append(lines, frameTop(c1, c2, innerW))
	for i, row := range rows {
		lines = append(lines, frameEdge(c1, c2, i, innerH, "│")+row+frameEdge(c1, c2, i, innerH, "│"))
	}
	lines = append(lines, frameBottom(c1, c2, innerW))
	return lines
}

// overlayArtFrame 生成覆盖式图像协议的占位块：发光边框照画，内部是空格占位，
// 第一行内嵌零宽哨兵，整帧写完后按坐标在原位发图。
func overlayArtFrame(img image.Image, w, h int, sentinel string) []string {
	innerW, innerH := w-2, h-2
	c1, c2 := frameColors(img)
	lines := make([]string, 0, h)
	lines = append(lines, frameTop(c1, c2, innerW))
	for i := 0; i < innerH; i++ {
		mid := spaces(innerW)
		if i == 0 {
			mid = sentinel + spaces(innerW)
		}
		lines = append(lines, frameEdge(c1, c2, i, innerH, "│")+mid+frameEdge(c1, c2, i, innerH, "│"))
	}
	lines = append(lines, frameBottom(c1, c2, innerW))
	return lines
}

// frameColors 从图片里取两个主色做边框渐变：左上/右下两个区域的平均色并提亮。
func frameColors(img image.Image) (rgb, rgb) {
	if img == nil {
		return rgbViolet, rgbPink
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return rgbViolet, rgbPink
	}
	avgRegion := func(x0, y0, x1, y1 int) rgb {
		var r, g, bl, n uint64
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				pr, pg, pb, _ := img.At(x, y).RGBA()
				r += uint64(pr)
				g += uint64(pg)
				bl += uint64(pb)
				n++
			}
		}
		if n == 0 {
			return rgb{120, 120, 160}
		}
		return boostColor(rgb{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8)})
	}
	half := func(v int) int {
		if v < 2 {
			return 2
		}
		return v
	}
	c1 := avgRegion(0, 0, half(sw/2), half(sh/2))
	c2 := avgRegion(half(sw/2), half(sh/2), sw, sh)
	return c1, c2
}

// boostColor 把颜色往高饱和、高亮度方向推一点，让边框在深色背景上不发灰。
func boostColor(c rgb) rgb {
	// 混入 25% 白色提亮，同时保持色相。
	mix := func(v uint8) uint8 {
		f := float64(v)
		out := f*0.82 + 255*0.18
		if out > 255 {
			out = 255
		}
		if out < 70 {
			out += 50
		}
		return uint8(out)
	}
	return rgb{mix(c.r), mix(c.g), mix(c.b)}
}

func frameTop(c1, c2 rgb, innerW int) string {
	var sb strings.Builder
	sb.WriteString(fgSeq(c1, "╭"))
	for i := 0; i < innerW; i++ {
		t := 0.0
		if innerW > 1 {
			t = float64(i) / float64(innerW-1)
		}
		sb.WriteString(fgSeq(lerpRGB(c1, c2, t), "─"))
	}
	sb.WriteString(fgSeq(c2, "╮"))
	return sb.String()
}

func frameBottom(c1, c2 rgb, innerW int) string {
	var sb strings.Builder
	sb.WriteString(fgSeq(c1, "╰"))
	for i := 0; i < innerW; i++ {
		t := 0.0
		if innerW > 1 {
			t = float64(i) / float64(innerW-1)
		}
		sb.WriteString(fgSeq(lerpRGB(c1, c2, t), "─"))
	}
	sb.WriteString(fgSeq(c2, "╯"))
	return sb.String()
}

func frameEdge(c1, c2 rgb, row, rows int, ch string) string {
	t := 0.0
	if rows > 1 {
		t = float64(row) / float64(rows-1)
	}
	return fgSeq(lerpRGB(c1, c2, t), ch)
}

// applyArtOverlay 收集整帧里的封面占位哨兵，替换成零宽空串：
//   - 象限块 / 关闭：只把哨兵抹掉，不产生图像。
//   - Kitty / iTerm2 / Sixel：按哨兵所在的屏幕坐标登记 tea.Image，交给
//     Bubble Tea v2 的 View.Images 统一绘制与维护，不再手写终端控制序列。
func (a *App) applyArtOverlay(frame string) string {
	reqs := a.artReqs
	a.artReqs = a.artReqs[:0]
	a.frameImages = a.frameImages[:0]
	a.setOverlaySeq("")

	if !a.overlayArt() {
		lines := strings.Split(frame, "\n")
		for i, line := range lines {
			lines[i] = stripArtLine(line, i, nil)
		}
		return strings.Join(lines, "\n")
	}

	type wanted struct {
		key        string
		x, y       int
		cols, rows int
	}
	var list []wanted
	lines := strings.Split(frame, "\n")
	for y, line := range lines {
		lines[y] = stripArtLine(line, y, func(x, yy, reqIdx int) {
			if reqIdx < 0 || reqIdx >= len(reqs) {
				return
			}
			r := reqs[reqIdx]
			if r.key == "" || r.cols < 1 || r.rows < 1 {
				return
			}
			list = append(list, wanted{key: r.key, x: x, y: yy, cols: r.cols, rows: r.rows})
		})
	}
	for _, w := range list {
		img := a.coverImages[w.key]
		if img == nil {
			continue
		}
		a.frameImages = append(a.frameImages, tea.Image{
			Image:  img,
			Key:    w.key,
			X:      w.x,
			Y:      w.y,
			Width:  w.cols,
			Height: w.rows,
			Fit:    tea.FitCover,
		})
	}
	if a.conptyIterm() {
		a.setOverlaySeq(a.conptyItermSeq(a.frameImages))
	}
	return strings.Join(lines, "\n")
}

// conptyItermSeq 生成 WezTerm/ConPTY 可用的 iTerm2 发图序列。
// 关键点：发图前先显示光标（\x1b[?25h），否则 ConPTY 会丢掉图片原点定位；
// 发完用保存/恢复光标包住，再把光标隐藏回去。
func (a *App) conptyItermSeq(images []tea.Image) string {
	var body strings.Builder
	for _, im := range images {
		if im.Image == nil || im.Width < 1 || im.Height < 1 {
			continue
		}
		encoded := a.itermEncoded(im.Key, im.Image, im.Width, im.Height)
		if encoded == "" {
			continue
		}
		body.WriteString("\x1b[")
		body.WriteString(itoa(im.Y + 1))
		body.WriteByte(';')
		body.WriteString(itoa(im.X + 1))
		body.WriteByte('H')
		body.WriteString("\x1b]1337;File=inline=1;width=")
		body.WriteString(itoa(im.Width))
		body.WriteString(";height=")
		body.WriteString(itoa(im.Height))
		body.WriteString(";preserveAspectRatio=0;doNotMoveCursor=1:")
		body.WriteString(encoded)
		body.WriteByte(0x07)
	}
	if body.Len() == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString("\x1b7\r\x1b[?25h") // 保存光标 → 显示光标（必须先于定位生效）
	out.WriteString(body.String())
	out.WriteString("\x1b8\x1b[?25l") // 恢复光标 → 重新隐藏
	return out.String()
}

// itermEncoded 把图片缩放到 im.Width×im.Height 字符格对应的像素并编码成 PNG base64。
// 结果按 key+尺寸缓存，界面反复刷新时不用重复缩放与编码。
func (a *App) itermEncoded(key string, img image.Image, cols, rows int) string {
	if img == nil || cols < 1 || rows < 1 {
		return ""
	}
	ck := key + "|" + itoa(cols) + "x" + itoa(rows)
	if a.itermB64 == nil {
		a.itermB64 = make(map[string]string)
	}
	if s, ok := a.itermB64[ck]; ok {
		return s
	}
	pw, ph := cols*12, rows*24
	if pw > 960 {
		pw = 960
	}
	if ph > 960 {
		ph = 960
	}
	resized := resizeRGBA(img, pw, ph)
	if resized == nil {
		return ""
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, resized); err != nil {
		return ""
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	if len(a.itermB64) >= 64 {
		a.itermB64 = make(map[string]string)
	}
	a.itermB64[ck] = encoded
	return encoded
}

// OutputWriter 返回包装后的终端输出。WezTerm/ConPTY 的 iTerm2 模式会在每帧文本写完后
// 追加显示光标+绝对定位的发图序列；其它终端直接透传。
func (a *App) OutputWriter(out io.Writer) io.Writer {
	if !a.conptyIterm() {
		return out
	}
	return &overlayWriter{out: out, app: a}
}

type overlayWriter struct {
	out io.Writer
	app *App
}

func (w *overlayWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if err != nil {
		return n, err
	}
	// 退出 alt screen 的清理帧不能再往上画封面，否则会留在主屏幕。
	if bytes.Contains(p, []byte("\x1b[?1049l")) {
		return n, nil
	}
	w.app.overlayMu.Lock()
	seq := w.app.overlaySeq
	w.app.overlayMu.Unlock()
	if seq == "" {
		return n, nil
	}
	if _, werr := io.WriteString(w.out, seq); werr != nil {
		return n, werr
	}
	return n, nil
}
