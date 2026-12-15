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
	"os"
	"strings"
)

type imageProtocol int

const (
	imgQuadrant imageProtocol = iota // 24 位色象限块（2×2 子像素/字符格），通用兜底
	imgKitty                         // Kitty 图形协议
	imgOff                           // 不加载真实封面
)

func (p imageProtocol) String() string {
	switch p {
	case imgKitty:
		return "kitty"
	case imgOff:
		return "off"
	default:
		return "quadrant"
	}
}

// detectImageProtocol 只读环境变量，不向终端发任何探测序列（避免和 Bubble Tea 抢 stdin）。
func detectImageProtocol() imageProtocol {
	term := strings.ToLower(os.Getenv("TERM"))
	prog := strings.ToLower(os.Getenv("TERM_PROGRAM"))

	// tmux / screen 里没有做 passthrough，Kitty 序列会被吞掉或显示成乱码。
	if os.Getenv("TMUX") != "" || strings.HasPrefix(term, "screen") {
		return imgQuadrant
	}
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "",
		strings.Contains(term, "kitty"),
		os.Getenv("GHOSTTY_RESOURCES_DIR") != "",
		prog == "ghostty",
		prog == "wezterm",
		os.Getenv("WEZTERM_EXECUTABLE") != "":
		return imgKitty
	}
	return imgQuadrant
}

// parseImageMode 解析 --image / MUSIC_TUI_IMAGE 的取值；auto 或空串走自动探测。
func parseImageMode(mode string) imageProtocol {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "kitty":
		return imgKitty
	case "quadrant", "blocks", "halfblock", "halfblocks":
		return imgQuadrant
	case "off", "none":
		return imgOff
	}
	return detectImageProtocol()
}

// SetImageMode 设置封面渲染协议：auto / kitty / quadrant / off。
func (a *App) SetImageMode(mode string) {
	a.imgProto = parseImageMode(mode)
	// 协议切换后旧的图形放置状态作废。
	a.imgPlaced = imgPlacement{}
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

// imgSentinel 是封面块里的零宽占位符：整帧拼好后由 applyArtOverlay 换成真正的
// Kitty 序列（需要发送时）或空串（已经画在终端上了）。用控制字符保证不占显示宽度。
const imgSentinel = "\x00IMG\x00"

const kittyChunkSize = 4096

// kittyDeleteSeq 按 image id 删除终端上已绘制的图像。
func kittyDeleteSeq(id int) string {
	if id <= 0 {
		return ""
	}
	return "\x1b_Ga=d,d=I,i=" + itoa(id) + ",q=2\x1b\\"
}

// kittyTransmitSeq 把图片编码成 PNG 后按 Kitty 协议分块传输并显示在光标处。
// C=1 不移动光标，q=2 关闭终端回包（避免污染 Bubble Tea 的输入流）。
func kittyTransmitSeq(id int, img image.Image, cols, rows int) string {
	if img == nil || cols < 1 || rows < 1 {
		return ""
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
	if encoded == "" {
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

// artRequest 是本帧正在请求的协议图像位置（逻辑尺寸，不含屏幕坐标）。
type artRequest struct {
	key        string
	cols, rows int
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
		return cover(sourceID, w, h)
	}
	if a.imgProto == imgKitty {
		// 记录本帧请求，applyArtOverlay 会把占位行换成真正的 Kitty 序列。
		a.artReq = artRequest{key: key, cols: w - 2, rows: h - 2}
		return kittyArtFrame(img, w, h)
	}
	return quadrantArtFrame(img, w, h)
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

// kittyArtFrame 生成 Kitty 模式下的占位块：发光边框照画，内部是空格占位，
// 第一行内嵌零宽哨兵，整帧拼好后替换成传输序列。
func kittyArtFrame(img image.Image, w, h int) []string {
	innerW, innerH := w-2, h-2
	c1, c2 := frameColors(img)
	lines := make([]string, 0, h)
	lines = append(lines, frameTop(c1, c2, innerW))
	for i := 0; i < innerH; i++ {
		mid := spaces(innerW)
		if i == 0 {
			mid = imgSentinel + spaces(innerW)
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

// applyArtOverlay 在整帧拼好后处理封面占位符：
//   - Kitty：需要新画或换了位置/尺寸时把哨兵换成传输序列，旧图先按 id 删除；
//     不再显示封面时在帧首插入删除序列。
//   - 其它协议：哨兵直接抹掉。
func (a *App) applyArtOverlay(frame string) string {
	if !strings.Contains(frame, imgSentinel) && a.imgPlaced.key == "" {
		if a.imgProto != imgKitty {
			return frame
		}
		return frame
	}
	if a.imgProto != imgKitty {
		a.artReq = artRequest{}
		return strings.ReplaceAll(frame, imgSentinel, "")
	}

	wanted := imgPlacement{}
	if a.artReq.key != "" {
		// 在带哨兵的原始帧里定位它所在的屏幕坐标（行号与显示列）。
		lines := strings.Split(frame, "\n")
		for y, line := range lines {
			if idx := strings.Index(line, imgSentinel); idx >= 0 {
				wanted = imgPlacement{
					key:  a.artReq.key,
					x:    styledWidth(line[:idx]),
					y:    y,
					cols: a.artReq.cols,
					rows: a.artReq.rows,
				}
				break
			}
		}
	}
	req := a.artReq
	a.artReq = artRequest{}

	placed := a.imgPlaced
	same := wanted.key != "" && placed.key == wanted.key &&
		placed.x == wanted.x && placed.y == wanted.y &&
		placed.cols == wanted.cols && placed.rows == wanted.rows
	if wanted.key == "" || same {
		if wanted.key == "" && placed.key != "" {
			a.imgPlaced = imgPlacement{}
			return kittyDeleteSeq(placed.id) + strings.ReplaceAll(frame, imgSentinel, "")
		}
		return strings.ReplaceAll(frame, imgSentinel, "")
	}

	img := a.coverImages[wanted.key]
	if img == nil {
		return strings.ReplaceAll(frame, imgSentinel, "")
	}
	id := a.imgNextID + 1
	a.imgNextID = id
	seq := ""
	if placed.key != "" {
		seq += kittyDeleteSeq(placed.id)
	}
	seq += kittyTransmitSeq(id, img, req.cols, req.rows)
	wanted.id = id
	a.imgPlaced = wanted
	return strings.Replace(frame, imgSentinel, seq, 1)
}
