package ui

// 终端高清图像层：把专辑封面按终端能力渲染成「像素级」画面。
//
// 调研过几个开源方案后的取舍：
//   - github.com/blacktop/go-termimg / chafa / timg：能力最全（Kitty / Sixel / iTerm2 /
//     半块字符），但 go-termimg 的协议探测会向 stdin 发查询并读取回复，和 Bubble Tea
//     抢输入；它的输出也假定「整屏由自己画」，没有配合 TUI 差量渲染的游标控制。
//   - Sixel：会推进光标并占掉若干行，Bubble Tea 逐行写屏时行号会对不上，之前的满屏
//     花屏就是这么来的，因此这里默认不启用。
//   - 最终方案：Kitty 图形协议（kitty / Ghostty / WezTerm 等支持，C=1 不移动光标、
//     q=2 不回包、按 image id 可精确删除）+ 全终端通用的 24 位色「象限块」渲染
//     （每个字符格 2×2 像素，比半块字符分辨率翻倍）。所有协议序列都只塞进占位行的
//     零宽位置，整帧宽度/行数不变，不会破坏 TUI 布局。

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"os"
	"strings"
)

type imageProtocol int

const (
	imgQuadrant imageProtocol = iota // 24 位色象限块（2×2 子像素/字符格），通用兜底
	imgKitty                         // Kitty 图形协议（kitty / Ghostty）
	imgIterm                         // iTerm2 内联图协议（WezTerm / iTerm2）
	imgOff                           // 不加载真实封面
)

func (p imageProtocol) String() string {
	switch p {
	case imgKitty:
		return "kitty"
	case imgIterm:
		return "iterm2"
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
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "",
		strings.Contains(term, "kitty"),
		os.Getenv("GHOSTTY_RESOURCES_DIR") != "",
		prog == "ghostty":
		return imgKitty
	// WezTerm 的 Kitty 图形协议在 Windows ConPTY 下不生效（APC 序列会被吞），
	// 但它完整支持 iTerm2 内联图协议，实测可用，所以 WezTerm 走 iTerm2 协议。
	case prog == "wezterm",
		os.Getenv("WEZTERM_EXECUTABLE") != "",
		prog == "iterm.app",
		prog == "iterm2":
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
	case "quadrant", "blocks", "halfblock", "halfblocks":
		return imgQuadrant
	case "off", "none":
		return imgOff
	}
	return detectImageProtocol()
}

// SetImageMode 设置封面渲染协议：auto / kitty / iterm2 / quadrant / off。
func (a *App) SetImageMode(mode string) {
	a.imgProto = parseImageMode(mode)
	// 协议切换后旧的图形放置状态作废。
	a.imgPlaced = map[string]imgPlacement{}
	a.imgPrevLines = nil
	a.kittyB64 = nil
	a.artReqs = a.artReqs[:0]
}

// overlayArt 判断当前协议是否使用「占位 + 帧尾发图」的覆盖式渲染（Kitty / iTerm2 内联图）。
func (a *App) overlayArt() bool {
	return a.imgProto == imgKitty || a.imgProto == imgIterm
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

// imgSentinel 是第 0 个图像请求的哨兵，保留给测试与单图场景直接使用。
var imgSentinel = artSentinel(0)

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

const kittyChunkSize = 4096

// kittyDeleteSeq 按 image id 删除终端上已绘制的图像。
func kittyDeleteSeq(id int) string {
	if id <= 0 {
		return ""
	}
	return "\x1b_Ga=d,d=I,i=" + itoa(id) + ",q=2\x1b\\"
}

// artDeleteSeq 返回当前协议下删除一张已绘制图像的序列。
// iTerm2 内联图没有独立的删除指令，离开页面后覆盖单元格即可清掉。
func (a *App) artDeleteSeq(id int) string {
	if a.imgProto != imgKitty {
		return ""
	}
	return kittyDeleteSeq(id)
}

// itermTransmitSeq 用 iTerm2 内联图协议在光标处显示 PNG。
// doNotMoveCursor=1 是 WezTerm 支持的扩展，发完图光标不动，方便嵌入整帧渲染。
func itermTransmitSeq(encoded string, cols, rows int) string {
	if encoded == "" || cols < 1 || rows < 1 {
		return ""
	}
	return "\x1b]1337;File=inline=1;width=" + itoa(cols) + ";height=" + itoa(rows) +
		";doNotMoveCursor=1:" + encoded + "\x07"
}

// kittyEncoded 把图片缩放到 cols×rows 对应的像素尺寸并编码成 PNG base64。
// 结果按 key+尺寸缓存，WezTerm 这类需要补发图像的终端重发时不用重新编码。
func (a *App) kittyEncoded(key string, img image.Image, cols, rows int) string {
	if img == nil || cols < 1 || rows < 1 {
		return ""
	}
	ck := key + "|" + itoa(cols) + "x" + itoa(rows)
	if a.kittyB64 == nil {
		a.kittyB64 = map[string]string{}
	}
	if s, ok := a.kittyB64[ck]; ok {
		return s
	}
	// 给到每格 12×24 像素的余量，比字符格更细腻；太大反而传输慢。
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
	if len(a.kittyB64) >= 64 {
		a.kittyB64 = map[string]string{}
	}
	a.kittyB64[ck] = encoded
	return encoded
}

// kittyTransmitSeq 把已编码的 PNG base64 按 Kitty 协议分块传输并显示在光标处。
// C=1 不移动光标，q=2 关闭终端回包（避免污染 Bubble Tea 的输入流）。
func kittyTransmitSeq(id int, encoded string, cols, rows int) string {
	if encoded == "" || cols < 1 || rows < 1 {
		return ""
	}
	var sb strings.Builder
	control := "a=T,f=100,i=" + itoa(id) + ",c=" + itoa(cols) + ",r=" + itoa(rows) + ",C=1,q=2"
	for off := 0; off < len(encoded); off += kittyChunkSize {
		end := off + kittyChunkSize
		if end > len(encoded) {
			end = len(encoded)
		}
		more := 0
		if end < len(encoded) {
			more = 1
		}
		sb.WriteString("\x1b_G")
		if off == 0 {
			sb.WriteString(control)
			sb.WriteString(",m=")
		} else {
			sb.WriteString("m=")
		}
		sb.WriteString(itoa(more))
		sb.WriteByte(';')
		sb.WriteString(encoded[off:end])
		sb.WriteString("\x1b\\")
	}
	return sb.String()
}

// isCellBoundImages 判断终端是否把 Kitty 图像绑定在单元格上。
// WezTerm 属于这种实现：单元格被重新写入文字/空格时可能盖住或擦掉图像，
// 所以覆盖到图像区域的行一旦重绘，需要把图像补发一次。
func isCellBoundImages() bool {
	return os.Getenv("WEZTERM_EXECUTABLE") != "" ||
		strings.EqualFold(os.Getenv("TERM_PROGRAM"), "wezterm")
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

// imgPlacement 记录终端上当前已放置的 Kitty 图像，用来判断是否需要重发或删除。
type imgPlacement struct {
	key        string
	id         int
	x, y       int
	cols, rows int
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

// artCommit 是一帧里要提交的图像放置状态：只有这一帧真的写出到终端
// （Writer 里检测到 ctl 序列）才生效，避免 Bubble Tea 在两次刷新之间
// 合并多帧、丢掉其中某帧的发图序列却把状态记成已放置。
type artCommit struct {
	ctl    string
	lines  []string
	placed map[string]imgPlacement
}

// ArtWriter 返回包装过的终端输出：真正写出含发图序列的帧时提交图像放置状态。
func (a *App) ArtWriter(out io.Writer) io.Writer {
	return &artWriter{out: out, app: a}
}

type artWriter struct {
	out io.Writer
	app *App
}

func (w *artWriter) Write(p []byte) (int, error) {
	w.app.commitArtFrame(p)
	return w.out.Write(p)
}

// commitArtFrame 在当前写出的帧包含待提交的发图序列时，提交放置状态。
func (a *App) commitArtFrame(p []byte) {
	a.artMu.Lock()
	defer a.artMu.Unlock()
	pend := a.artPending
	if pend == nil || pend.ctl == "" {
		return
	}
	if !bytes.Contains(p, []byte(pend.ctl)) {
		return
	}
	a.imgPlaced = pend.placed
	a.imgPrevLines = pend.lines
	a.artPending = nil
}

// resetArtPlacement 清空已放置记录，让下一次渲染重新发送全部图像（清屏/换协议后用）。
func (a *App) resetArtPlacement() {
	a.artMu.Lock()
	defer a.artMu.Unlock()
	a.imgPlaced = map[string]imgPlacement{}
	a.imgPrevLines = nil
	a.artPending = nil
}

// applyArtOverlay 在整帧拼好后处理封面占位符：
//   - 象限块 / 关闭：哨兵直接抹掉，不输出任何图形序列。
//   - Kitty / iTerm2 内联图：先去掉全部哨兵，再把「整帧文本写完之后」要执行的
//     发图/删图序列用保存/恢复光标包起来附在帧尾（按绝对坐标定位），避免后续文字盖住图像。
func (a *App) applyArtOverlay(frame string) string {
	reqs := a.artReqs
	a.artReqs = a.artReqs[:0]

	if !a.overlayArt() {
		lines := strings.Split(frame, "\n")
		for i, line := range lines {
			lines[i] = stripArtLine(line, i, nil)
		}
		return strings.Join(lines, "\n")
	}

	a.artMu.Lock()
	defer a.artMu.Unlock()
	a.artPending = nil

	type wanted struct {
		slot       string
		key        string
		x, y       int
		cols, rows int
	}
	var list []wanted
	seen := map[string]int{}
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
			slot := r.key + "|" + itoa(r.cols) + "x" + itoa(r.rows)
			if n := seen[slot]; n > 0 {
				slot += "#" + itoa(n)
			}
			seen[slot]++
			list = append(list, wanted{slot: slot, key: r.key, x: x, y: yy, cols: r.cols, rows: r.rows})
		})
	}
	frame = strings.Join(lines, "\n")

	prev := a.imgPrevLines
	if a.imgPlaced == nil {
		a.imgPlaced = map[string]imgPlacement{}
	}
	next := make(map[string]imgPlacement, len(list))
	var deletes, sends []string
	for _, w := range list {
		old, ok := a.imgPlaced[w.slot]
		// WezTerm 等把图像绑在单元格上的终端：覆盖到图像的行一旦重绘，
		// 图像可能被盖住或擦掉，需要补发一次。
		dirty := false
		if a.imgCellBound && len(prev) > 0 {
			for r := w.y; r < w.y+w.rows; r++ {
				cur, oldLine := "", ""
				if r >= 0 && r < len(lines) {
					cur = lines[r]
				}
				if r >= 0 && r < len(prev) {
					oldLine = prev[r]
				}
				if cur != oldLine {
					dirty = true
					break
				}
			}
		}
		if ok && !dirty && old.key == w.key && old.x == w.x && old.y == w.y && old.cols == w.cols && old.rows == w.rows {
			next[w.slot] = old
			continue
		}
		if ok {
			if seq := a.artDeleteSeq(old.id); seq != "" {
				deletes = append(deletes, seq)
			}
		}
		img := a.coverImages[w.key]
		if img == nil {
			continue
		}
		encoded := a.kittyEncoded(w.key, img, w.cols, w.rows)
		if encoded == "" {
			continue
		}
		id := a.imgNextID + 1
		a.imgNextID = id
		next[w.slot] = imgPlacement{key: w.key, id: id, x: w.x, y: w.y, cols: w.cols, rows: w.rows}
		pos := "\x1b[" + itoa(w.y+1) + ";" + itoa(w.x+1) + "H"
		if a.imgProto == imgIterm {
			sends = append(sends, pos+itermTransmitSeq(encoded, w.cols, w.rows))
		} else {
			sends = append(sends, pos+kittyTransmitSeq(id, encoded, w.cols, w.rows))
		}
	}
	// 不再显示的图按 id 删除。
	for slot, old := range a.imgPlaced {
		if _, ok := next[slot]; !ok {
			if seq := a.artDeleteSeq(old.id); seq != "" {
				deletes = append(deletes, seq)
			}
		}
	}
	if len(deletes) == 0 && len(sends) == 0 {
		// 没有要发送的序列（例如 iTerm2 模式下图像离屏）：放置记录直接更新即可。
		a.imgPlaced = next
		a.imgPrevLines = append([]string(nil), lines...)
		return frame
	}
	var ctl strings.Builder
	// WezTerm 在光标隐藏（DECRST ?25l，Bubble Tea 启动后默认隐藏光标）时会把
	// iTerm2 内联图画到屏幕左下角，这里发图期间临时显示光标，结束后再隐藏回去。
	if a.imgProto == imgIterm {
		ctl.WriteString("\x1b[?25h")
	}
	ctl.WriteString("\x1b7") // 保存光标
	// Bubble Tea 的差量渲染逐行比较，与上一帧完全相同的行会整行跳过（连同行尾拼的
	// 控制序列）。补发同一张图时控制序列本来与上一帧逐字节相同，会被整行跳过，
	// 于是被重绘行擦掉的图像永远补不回来，屏幕上就出现横向黑带。
	// 保存光标后插入一个只移动光标列号的帧序号：后面的发图序列都自带绝对定位，
	// 结束时恢复光标，所以它没有任何可见效果，只保证帧尾每次都不一样、一定被写出。
	a.artNonce++
	ctl.WriteString("\x1b[" + itoa(a.artNonce%9+1) + "G")
	for _, d := range deletes {
		ctl.WriteString(d)
	}
	for _, s := range sends {
		ctl.WriteString(s)
	}
	ctl.WriteString("\x1b8") // 恢复光标
	if a.imgProto == imgIterm {
		ctl.WriteString("\x1b[?25l")
	}
	ctlStr := ctl.String()
	// 放置状态延迟到真正写出这一帧时再提交（见 commitArtFrame）。
	a.artPending = &artCommit{ctl: ctlStr, lines: append([]string(nil), lines...), placed: next}
	return frame + ctlStr
}
