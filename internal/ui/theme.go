package ui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// 配色：深色终端以深空蓝紫为底，主色紫罗兰，辅以玫红与青色做渐变。
// 亮色/暗色终端各一套。
var (
	colorAccent    = lipgloss.AdaptiveColor{Light: "#5B3FD9", Dark: "#9B8CFF"}
	colorAccent2   = lipgloss.AdaptiveColor{Light: "#BE2775", Dark: "#F472B6"}
	colorCyan      = lipgloss.AdaptiveColor{Light: "#0369A1", Dark: "#38BDF8"}
	colorGreen     = lipgloss.AdaptiveColor{Light: "#047857", Dark: "#34D399"}
	colorRed       = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	colorAmber     = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	colorText      = lipgloss.AdaptiveColor{Light: "#1E2433", Dark: "#E6E9F2"}
	colorMuted     = lipgloss.AdaptiveColor{Light: "#586174", Dark: "#9AA3B8"}
	colorFaint     = lipgloss.AdaptiveColor{Light: "#8B93A5", Dark: "#636B82"}
	colorBorder    = lipgloss.AdaptiveColor{Light: "#D3D8E2", Dark: "#2B3144"}
	colorBorderHi  = lipgloss.AdaptiveColor{Light: "#7C6BE0", Dark: "#5B4BB8"}
	colorSelect    = lipgloss.AdaptiveColor{Light: "#E9E3FF", Dark: "#2A2456"}
	colorSelText   = lipgloss.AdaptiveColor{Light: "#2B1B82", Dark: "#FFFFFF"}
	colorSelSub    = lipgloss.AdaptiveColor{Light: "#4B3B9A", Dark: "#D6CFFA"}
	colorSurface2  = lipgloss.AdaptiveColor{Light: "#E2E6F0", Dark: "#222739"}
	colorOnAccent  = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#14111F"}
	colorSidebarBg = lipgloss.AdaptiveColor{Light: "#F1F3F9", Dark: "#12151F"}
)

// rgb 是渐变色标。
type rgb struct{ r, g, b uint8 }

// 极光渐变色标：紫罗兰 → 玫红 → 青。
var (
	rgbViolet = rgb{155, 140, 255}
	rgbPink   = rgb{244, 114, 182}
	rgbCyan   = rgb{56, 189, 248}
	rgbDim    = rgb{58, 64, 84}
)

var (
	styleTabOn    = lipgloss.NewStyle().Bold(true).Foreground(colorOnAccent).Background(colorAccent).Padding(0, 1)
	styleTabOff   = lipgloss.NewStyle().Foreground(colorMuted).Padding(0, 1)
	styleSelected = lipgloss.NewStyle().Background(colorSelect).Foreground(colorSelText).Bold(true)
	stylePlaying  = lipgloss.NewStyle().Foreground(colorGreen).Bold(true)
	styleMuted    = lipgloss.NewStyle().Foreground(colorMuted)
	styleFaint    = lipgloss.NewStyle().Foreground(colorFaint)
	styleAccent   = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	stylePink     = lipgloss.NewStyle().Foreground(colorAccent2)
	styleCyan     = lipgloss.NewStyle().Foreground(colorCyan)
	styleError    = lipgloss.NewStyle().Foreground(colorRed)
	styleNotice   = lipgloss.NewStyle().Foreground(colorGreen)
	styleText     = lipgloss.NewStyle().Foreground(colorText)
	styleBold     = lipgloss.NewStyle().Foreground(colorText).Bold(true)
	styleBarOn    = lipgloss.NewStyle().Foreground(colorAccent)
	styleBarOff   = lipgloss.NewStyle().Foreground(colorFaint)
	styleBorder   = lipgloss.NewStyle().Foreground(colorBorder)
	styleBorderHi = lipgloss.NewStyle().Foreground(colorBorderHi)
	styleHelpBox  = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorAccent).
			Padding(1, 2)
	styleSectionTitle = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styleColHead      = lipgloss.NewStyle().Foreground(colorFaint).Bold(true)
	styleLyric        = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#374151", Dark: "#B8BFD0"})
	styleLyricBand    = lipgloss.NewStyle().
				Foreground(colorOnAccent).
				Background(colorAccent).
				Bold(true)
	styleTitlePill = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#FFFFFF"}).
			Background(colorAccent).
			Bold(true).
			Padding(0, 2)
	styleKeyCap   = lipgloss.NewStyle().Foreground(colorAccent).Background(colorSurface2).Bold(true)
	styleMetaChip = lipgloss.NewStyle().Foreground(colorMuted).Background(colorSurface2).Padding(0, 1)
)

// metaChip 把一段元信息（更新频率、曲目数、播放量）渲染成浅底胶囊。
func metaChip(s string) string {
	if s == "" {
		return ""
	}
	return styleMetaChip.Render(s)
}

// ---- 渐变小工具 ----

func lerpRGB(a, b rgb, t float64) rgb {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return rgb{
		r: uint8(float64(a.r) + (float64(b.r)-float64(a.r))*t + 0.5),
		g: uint8(float64(a.g) + (float64(b.g)-float64(a.g))*t + 0.5),
		b: uint8(float64(a.b) + (float64(b.b)-float64(a.b))*t + 0.5),
	}
}

// rampAt 在多个色标之间按 t∈[0,1] 取色。
func rampAt(t float64, stops []rgb) rgb {
	if len(stops) == 0 {
		return rgb{255, 255, 255}
	}
	if len(stops) == 1 || t <= 0 {
		return stops[0]
	}
	if t >= 1 {
		return stops[len(stops)-1]
	}
	pos := t * float64(len(stops)-1)
	i := int(pos)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return lerpRGB(stops[i], stops[i+1], pos-float64(i))
}

func fgSeq(c rgb, s string) string {
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", c.r, c.g, c.b, s)
}

// gradientText 按显示列逐字着色，从 stops 的第一个色标渐变到最后一个。
func gradientText(s string, stops ...rgb) string {
	w := textWidth(s)
	if w <= 0 || len(stops) == 0 {
		return s
	}
	var sb strings.Builder
	col := 0
	for _, r := range s {
		rw := runeWidth(r)
		t := 0.0
		if w > 1 {
			t = float64(col) / float64(w-1)
		}
		sb.WriteString(fgSeq(rampAt(t, stops), string(r)))
		col += rw
	}
	return sb.String()
}

// gradientRule 画一条从 a 渐变到 b 的细横线，宽度恰好为 w。
func gradientRule(w int, a, b rgb) string {
	if w <= 0 {
		return ""
	}
	var sb strings.Builder
	sb.Grow(w * 22)
	for i := 0; i < w; i++ {
		t := 0.0
		if w > 1 {
			t = float64(i) / float64(w-1)
		}
		sb.WriteString(fgSeq(lerpRGB(a, b, t), "─"))
	}
	return sb.String()
}

// auroraRule 是界面里通用的极光分隔线：从紫罗兰渐变到暗边框色。
func auroraRule(w int) string {
	return gradientRule(w, rgbViolet, rgbDim)
}

// gradientBar 画一条带极光渐变的进度条：已播部分从紫到粉再到青，未播部分为暗色。
func gradientBar(width int, ratio float64, playing bool) string {
	if width <= 0 {
		return ""
	}
	ratio = clampFloat(ratio, 0, 1)
	filled := clampInt(int(ratio*float64(width)), 0, width)
	var sb strings.Builder
	sb.Grow(width * 24)
	for i := 0; i < filled; i++ {
		t := 0.0
		if width > 1 {
			t = float64(i) / float64(width-1)
		}
		c := rampAt(t, []rgb{rgbViolet, rgbPink, rgbCyan})
		sb.WriteString(fgSeq(c, "━"))
	}
	if filled < width {
		head := rgbPink
		if !playing {
			head = rgbViolet
		}
		sb.WriteString(fgSeq(head, "●"))
		rest := width - filled - 1
		if rest > 0 {
			sb.WriteString(styleBarOff.Render(strings.Repeat("─", rest)))
		}
	}
	return sb.String()
}

// ---- 面板（标题嵌在边框里） ----

// panelTop 生成圆角面板的顶边：╭─ 标题 ───── 右侧信息 ─╮，宽度恰为 width。
func panelTop(title, right string, width int, focused bool) string {
	if width < 6 {
		return ""
	}
	border := styleBorder
	titleSt := styleMuted
	if focused {
		border = styleBorderHi
		titleSt = styleAccent
	}
	// 边框字符用 border 样式，内部文字用各自样式，保证总宽 = width。
	inner := width - 2
	var sb strings.Builder
	sb.WriteString(border.Render("╭"))
	used := 0
	put := func(s string) {
		sb.WriteString(s)
		used += styledWidth(s)
	}
	if title != "" && inner >= 6 {
		put(border.Render("─ "))
		tw := minInt(textWidth(title), inner-4)
		put(titleSt.Render(truncate(title, tw)))
		used += 1 // 标题后的空格
		sb.WriteByte(' ')
	} else {
		put(border.Render("─"))
	}
	rightPart := ""
	if right != "" && inner-used >= textWidth(right)+5 {
		rightPart = " " + right + " " + border.Render("─")
	}
	fill := inner - used - styledWidth(rightPart)
	if fill < 0 {
		fill = 0
	}
	sb.WriteString(border.Render(strings.Repeat("─", fill)))
	if rightPart != "" {
		sb.WriteString(rightPart)
	}
	sb.WriteString(border.Render("╮"))
	return sb.String()
}

// panelBottom 生成圆角面板的底边，宽度恰为 width。
func panelBottom(width int, focused bool) string {
	if width < 2 {
		return ""
	}
	border := styleBorder
	if focused {
		border = styleBorderHi
	}
	return border.Render("╰" + strings.Repeat("─", width-2) + "╯")
}

// panelLines 把 body 装进带标题的圆角面板，返回恰好 height 行、每行宽 width。
func panelLines(title, right string, body []string, width, height int, focused bool) []string {
	if width < 6 || height < 2 {
		return nil
	}
	border := styleBorder
	if focused {
		border = styleBorderHi
	}
	innerW := width - 2
	out := make([]string, 0, height)
	out = append(out, panelTop(title, right, width, focused))
	rows := height - 2
	for i := 0; i < rows; i++ {
		line := ""
		if i < len(body) {
			line = body[i]
		}
		out = append(out, border.Render("│")+padStyled(line, innerW)+border.Render("│"))
	}
	out = append(out, panelBottom(width, focused))
	return out
}

// keyHints 把若干「按键, 说明」渲染成一行键帽提示。
func keyHints(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		key := styleKeyCap.Render(" " + pairs[i] + " ")
		label := styleFaint.Render(" " + pairs[i+1])
		parts = append(parts, key+label)
	}
	return strings.Join(parts, "  ")
}

// ---- 来源配色 ----

type sourcePalette struct {
	fg lipgloss.AdaptiveColor
	bg lipgloss.AdaptiveColor
}

var sourcePalettes = map[string]sourcePalette{
	"kugou":    {fg: lipgloss.AdaptiveColor{Light: "#0369A1", Dark: "#7DD3FC"}, bg: lipgloss.AdaptiveColor{Light: "#E0F2FE", Dark: "#12324A"}},
	"netease":  {fg: lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#FCA5A5"}, bg: lipgloss.AdaptiveColor{Light: "#FEE2E2", Dark: "#43191D"}},
	"qq":       {fg: lipgloss.AdaptiveColor{Light: "#047857", Dark: "#6EE7B7"}, bg: lipgloss.AdaptiveColor{Light: "#D1FAE5", Dark: "#0F3A2E"}},
	"kuwo":     {fg: lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FCD34D"}, bg: lipgloss.AdaptiveColor{Light: "#FEF3C7", Dark: "#3E2F0E"}},
	"migu":     {fg: lipgloss.AdaptiveColor{Light: "#BE185D", Dark: "#F9A8D4"}, bg: lipgloss.AdaptiveColor{Light: "#FCE7F3", Dark: "#3F1A30"}},
	"soda":     {fg: lipgloss.AdaptiveColor{Light: "#0E7490", Dark: "#67E8F9"}, bg: lipgloss.AdaptiveColor{Light: "#CFFAFE", Dark: "#0E343D"}},
	"bilibili": {fg: lipgloss.AdaptiveColor{Light: "#BE123C", Dark: "#FDA4AF"}, bg: lipgloss.AdaptiveColor{Light: "#FFE4E6", Dark: "#401D27"}},
}

var defaultPalette = sourcePalette{
	fg: lipgloss.AdaptiveColor{Light: "#475569", Dark: "#CBD5E1"},
	bg: lipgloss.AdaptiveColor{Light: "#E2E8F0", Dark: "#252A3A"},
}

var accentPalette = sourcePalette{
	fg: lipgloss.AdaptiveColor{Light: "#5B3FD9", Dark: "#C4B5FD"},
	bg: lipgloss.AdaptiveColor{Light: "#EDE9FE", Dark: "#2B2557"},
}

func paletteFor(sourceID string) sourcePalette {
	if sourceID == "" || sourceID == "all" {
		return accentPalette
	}
	if p, ok := sourcePalettes[sourceID]; ok {
		return p
	}
	return defaultPalette
}

// sourceDot 返回某来源的彩色圆点。
func sourceDot(sourceID string) string {
	p := paletteFor(sourceID)
	return lipgloss.NewStyle().Foreground(p.fg).Render("●")
}

// sourceTag 返回列表里使用的来源标记：「● 酷狗」，宽度恰为 w。
// 比整块底色胶囊更克制，整列排下来不会抢曲名的视觉重心。
func sourceTag(sourceID, badge string, w int) string {
	if w <= 0 {
		return ""
	}
	p := paletteFor(sourceID)
	if w < 4 {
		return lipgloss.NewStyle().Foreground(p.fg).Render(padRight(truncate(badge, w), w))
	}
	text := "● " + truncate(badge, w-2)
	text = padRight(text, w)
	return lipgloss.NewStyle().Foreground(p.fg).Render(text)
}

// sourceBadgePill 把来源短标签渲染成宽度恰为 w 的彩色胶囊。
func sourceBadgePill(sourceID, badge string, w int) string {
	if w <= 0 {
		return ""
	}
	p := paletteFor(sourceID)
	inner := w - 2
	if inner < 1 {
		return lipgloss.NewStyle().Foreground(p.fg).Render(padRight(truncate(badge, w), w))
	}
	text := " " + padRight(truncate(badge, inner), inner) + " "
	return lipgloss.NewStyle().Foreground(p.fg).Background(p.bg).Render(text)
}

// ---- 文本宽度工具 ----

// isVariationSelector 判断是否是变体选择符（如 emoji 的 VS16）：它只改变前一个
// 字符的字形，终端里始终零宽，不能按 1 格算。
func isVariationSelector(r rune) bool {
	return (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF)
}

// zeroWidthRune 判断是否是会被终端按零宽处理、但部分终端（WezTerm / Windows
// ConPTY 下实测）实际按 1 格绘制的字符：主要是泰语、阿拉伯语等的组合附加符号。
func zeroWidthRune(r rune) bool {
	if r < 0x0300 || isVariationSelector(r) {
		return false
	}
	if r < 0x20 || unicode.IsControl(r) {
		return false
	}
	return ansi.StringWidth(string(r)) == 0
}

// combiningCells 统计字符串里按零宽字符处理、但需要按 1 格预留位置的字符数。
// 纯 ASCII 文本直接跳过，避免给每帧渲染增加开销。
func combiningCells(s string) int {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return 0
	}
	n := 0
	for _, r := range s {
		if zeroWidthRune(r) {
			n++
		}
	}
	return n
}

// runeWidth 返回单个字符占用的列数：中文等宽字符 2 列，组合附加符号按 1 列。
func runeWidth(r rune) int {
	if r < 0x0300 {
		return ansi.StringWidth(string(r))
	}
	if isVariationSelector(r) {
		return 0
	}
	if w := ansi.StringWidth(string(r)); w > 0 {
		return w
	}
	if zeroWidthRune(r) {
		return 1
	}
	return 0
}

// textWidth 返回纯文本的显示宽度（中文占 2 列）。
// 组合附加符号（如泰语声调、变音符号）在 WezTerm / ConPTY 里会单独占 1 格，
// 若按零宽计算会让整行被低估、超出终端宽度后自动换行并把整个 alt screen 顶乱，
// 所以这里统一按 1 列预留。
func textWidth(s string) int { return ansi.StringWidth(s) + combiningCells(s) }

// styledWidth 返回可能带 ANSI 样式的字符串的显示宽度。
func styledWidth(s string) int { return textWidth(s) }

// cutWidth 把可能带 ANSI 样式的字符串按显示宽度裁剪到不超过 w（不加省略号）。
func cutWidth(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if styledWidth(s) <= w {
		return s
	}
	lo, hi, best := 0, w, ""
	for lo <= hi {
		mid := (lo + hi) / 2
		cand := ansi.Truncate(s, mid, "")
		if styledWidth(cand) <= w {
			best = cand
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return best
}

// truncate 按显示宽度截断，超出部分用省略号。
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if textWidth(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return cutWidth(s, w-1) + "…"
}

// padRight 右侧补齐空格到指定宽度。
func padRight(s string, w int) string {
	s = truncate(s, w)
	if gap := w - textWidth(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

// padLeft 左侧补齐空格到指定宽度（数字列右对齐）。
func padLeft(s string, w int) string {
	s = truncate(s, w)
	if gap := w - textWidth(s); gap > 0 {
		return strings.Repeat(" ", gap) + s
	}
	return s
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(" ", n)
}

func clampInt(v, low, high int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// clock 把时长格式化成 mm:ss。
func clock(d interface{ Seconds() float64 }) string {
	total := int(d.Seconds())
	if total < 0 {
		total = 0
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}

// rowLayout 是一行歌曲的列宽分配，width 恒等于实际渲染宽度。
// 窄屏时依次隐藏来源列与歌手列。
type rowLayout struct {
	width      int
	titleW     int
	artistW    int
	showArtist bool
	showBadge  bool
}

const (
	rowLead      = 10 // 前导 2 + 标记 2 + 序号 4 + 收藏 2
	rowGap       = 2  // 曲名与歌手之间的间隔
	rowDurW      = 5  // 时长
	rowBadgeW    = 6  // 来源
	rowMinTitle  = 8
	rowMinArtist = 6
)

// newRowLayout 在给定宽度内分配列宽。
func newRowLayout(width int) rowLayout {
	if width < rowLead+rowGap+rowDurW {
		width = rowLead + rowGap + rowDurW
	}

	// 完整列：曲名、歌手、时长、来源
	rest := width - rowLead - rowGap - 1 - rowDurW - 1 - rowBadgeW
	if rest >= rowMinTitle+rowMinArtist {
		artistW := clampInt(rest*30/100, rowMinArtist, 22)
		return rowLayout{width: width, titleW: rest - artistW, artistW: artistW, showArtist: true, showBadge: true}
	}

	// 窄屏：先去掉来源列
	rest = width - rowLead - rowGap - 1 - rowDurW
	if rest >= rowMinTitle+rowMinArtist {
		artistW := clampInt(rest*30/100, rowMinArtist, 22)
		return rowLayout{width: width, titleW: rest - artistW, artistW: artistW, showArtist: true}
	}

	// 极窄：只留曲名与时长
	return rowLayout{width: width, titleW: width - rowLead - rowGap - rowDurW}
}
