package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"music_demo/internal/catalog"
)

// 亮色/暗色终端各一套配色。
var (
	colorAccent = lipgloss.AdaptiveColor{Light: "#4F3BD6", Dark: "#9D8CFF"}
	colorPink   = lipgloss.AdaptiveColor{Light: "#C2246B", Dark: "#FF7EB6"}
	colorGreen  = lipgloss.AdaptiveColor{Light: "#0F7B4F", Dark: "#5BE49B"}
	colorRed    = lipgloss.AdaptiveColor{Light: "#B3261E", Dark: "#FF6B6B"}
	colorMuted  = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#7A8194"}
	colorFaint  = lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#4E5462"}
	colorBorder = lipgloss.AdaptiveColor{Light: "#CBD2DC", Dark: "#3A3F4B"}
	colorSelect = lipgloss.AdaptiveColor{Light: "#E7E3FF", Dark: "#332B5C"}
)

var (
	styleTitle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colorAccent).Padding(0, 1)
	styleTabOn    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colorAccent).Padding(0, 1)
	styleTabOff   = lipgloss.NewStyle().Foreground(colorMuted).Padding(0, 1)
	stylePane     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorBorder)
	styleSelected = lipgloss.NewStyle().Background(colorSelect).Foreground(colorAccent).Bold(true)
	stylePlaying  = lipgloss.NewStyle().Foreground(colorGreen).Bold(true)
	styleMuted    = lipgloss.NewStyle().Foreground(colorMuted)
	styleFaint    = lipgloss.NewStyle().Foreground(colorFaint)
	styleAccent   = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	stylePink     = lipgloss.NewStyle().Foreground(colorPink)
	styleError    = lipgloss.NewStyle().Foreground(colorRed)
	styleNotice   = lipgloss.NewStyle().Foreground(colorGreen)
	styleBarOn    = lipgloss.NewStyle().Foreground(colorAccent)
	styleBarOff   = lipgloss.NewStyle().Foreground(colorFaint)
	styleHelpBox  = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorAccent).
			Padding(1, 2)
	styleSectionTitle = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styleColHead      = lipgloss.NewStyle().Foreground(colorFaint).Bold(true)
	styleChip         = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styleLyric        = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#374151", Dark: "#C7CBD6"})
	styleLyricActive  = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	// styleLyricBand 是当前歌词行的底色样式。
	styleLyricBand = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(colorAccent).
			Bold(true)
)

// textWidth 返回纯文本的显示宽度（中文占 2 列）。
func textWidth(s string) int { return ansi.StringWidth(s) }

// styledWidth 返回可能带 ANSI 样式的字符串的显示宽度。
func styledWidth(s string) int { return lipgloss.Width(s) }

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
	return ansi.Truncate(s, w-1, "") + "…"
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
	rowLead      = 9 // 前导 2 + 标记 2 + 序号 4 + 收藏 1
	rowGap       = 2 // 曲名与歌手之间的间隔
	rowDurW      = 5 // 时长
	rowBadgeW    = 6 // 来源
	rowMinTitle  = 8
	rowMinArtist = 6
)

// rankHeaderRows 是排行页左栏标题、封面与换源提示占用的行数。
const rankHeaderRows = 5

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

// badgeText 把来源名压缩到 6 列以内。
func badgeText(song catalog.Song) string {
	return padRight(truncate(song.Badge(), 6), 6)
}
