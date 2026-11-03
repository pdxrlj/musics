package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// sourceArt 是某个音乐源的 ASCII 封面素材。
type sourceArt struct {
	Name  string   // 封面中心文字（窄字符，便于居中对齐）
	Gem   string   // 单行强调符，用在标签与行首
	Motif []string // 图案行，循环填充封面
}

// artAll 是「全部来源」使用的封面。
var artAll = sourceArt{
	Name:  "ALL",
	Gem:   "✦",
	Motif: []string{"✦ ✧ ✦ ✧ ✦", "▁▃▅▇▅▃▁▃▅", "☁ ♪ ☁ ♪ ☁"},
}

// sourceArts 为每个音乐源准备了一套独立的图样。
var sourceArts = map[string]sourceArt{
	"kugou": {
		Name:  "KUGOU",
		Gem:   "♫",
		Motif: []string{"♫ ▂▄▆█▆▄▂ ♫", "▁▃▅▇▅▃▁▃▅", "♫ ♪ ♫ ♪ ♫"},
	},
	"netease": {
		Name:  "163",
		Gem:   "☁",
		Motif: []string{"☁ ☁ ☁ ☁ ☁", "▁▂▃▄▅▆▇█▇▆", "☁ ♪ ☁ ♪ ☁"},
	},
	"qq": {
		Name:  "QQ",
		Gem:   "♬",
		Motif: []string{"♬ ♪ ♫ ♬ ♪", "█▇▆▅▄▃▂▁▂▃", "♪ ♬ ♪ ♬ ♪"},
	},
	"kuwo": {
		Name:  "KUWO",
		Gem:   "◉",
		Motif: []string{"◉ ○ ◉ ○ ◉", "▅▄▃▂▁▂▃▄▅", "○ ◉ ○ ◉ ○"},
	},
	"migu": {
		Name:  "MIGU",
		Gem:   "▷",
		Motif: []string{"▷ ▷ ▷ ▷ ▷", "▃▅▇█▇▅▃▁▃", "▷ ◁ ▷ ◁ ▷"},
	},
	"bilibili": {
		Name:  "BILI",
		Gem:   "▶",
		Motif: []string{"▶ ◀ ▶ ◀ ▶", "▇▅▃▁▃▅▇█▇", "◀ ▶ ◀ ▶ ◀"},
	},
	"library": {
		Name:  "LIB",
		Gem:   "❖",
		Motif: []string{"❖ ♥ ❖ ♥ ❖", "▁▃▅▇ ♥ ▇▅▃", "♪ ▂▄▆ ♪ ▆▄▂"},
	},
}

var defaultArt = sourceArt{
	Name:  "MUSIC",
	Gem:   "♪",
	Motif: []string{"♪ · ♫ · ♪", "▁▂▃▅▇▅▃▂▁", "♫ ♪ ♫ ♪ ♫"},
}

// artKey 把空的来源 ID 映射成「全部来源」。
func artKey(sourceID string) string {
	if strings.TrimSpace(sourceID) == "" {
		return "all"
	}
	return sourceID
}

// artFor 返回某个来源的封面素材，未知来源回落到通用图案。
func artFor(sourceID string) sourceArt {
	key := artKey(sourceID)
	if key == "all" {
		return artAll
	}
	if art, ok := sourceArts[key]; ok {
		return art
	}
	return defaultArt
}

// gemFor 返回某来源的单行强调符。
func gemFor(sourceID string) string { return artFor(sourceID).Gem }

// centerText 按显示宽度居中，返回宽度恰好为 w 的字符串。
func centerText(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = truncate(s, w)
	gap := w - textWidth(s)
	if gap <= 0 {
		return s
	}
	left := gap / 2
	return spaces(left) + s + spaces(gap-left)
}

// cover 生成 w×h 的 ASCII 封面（含圆角边框），每行显示宽度恰好等于 w。
func cover(sourceID string, w, h int) []string {
	if w < 9 {
		w = 9
	}
	if h < 3 {
		h = 3
	}
	art := artFor(sourceID)
	inner := w - 2
	rows := h - 2
	center := rows / 2

	lines := make([]string, 0, h)
	lines = append(lines, "╭"+strings.Repeat("─", inner)+"╮")
	if rows >= 5 {
		// 行数够就多留白、只点两行花纹，整框平铺会糊成一片白块。
		spread := rows / 4
		if spread < 2 {
			spread = 2
		}
		motif := strings.TrimSpace(art.Motif[0])
		for i := 0; i < rows; i++ {
			var content string
			switch {
			case i == center:
				content = centerText(art.Name, inner)
			case i == center-spread || i == center+spread:
				content = centerText(motif, inner)
			default:
				content = spaces(inner)
			}
			lines = append(lines, "│"+content+"│")
		}
	} else {
		// 两三行的小框塞不下留白，平铺花纹反而更像一张封面。
		for i := 0; i < rows; i++ {
			var content string
			if i == center {
				content = centerText(art.Name, inner)
			} else {
				content = tileMotif(art.Motif[i%len(art.Motif)], inner)
			}
			lines = append(lines, "│"+content+"│")
		}
	}
	lines = append(lines, "╰"+strings.Repeat("─", inner)+"╯")
	return lines
}

// hardCut 按显示宽度硬截断，不追加省略号（用于 ASCII 图案）。
func hardCut(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "")
}

// tileMotif 把图案横向平铺并用空格补齐到 w，避免出现省略号破坏对称。
func tileMotif(pattern string, w int) string {
	if w <= 0 {
		return ""
	}
	pattern = strings.TrimRight(hardCut(pattern, w), " ")
	if pattern == "" {
		return spaces(w)
	}

	pw := textWidth(pattern)
	var b strings.Builder
	for textWidth(b.String())+pw+1 <= w {
		b.WriteString(pattern)
		b.WriteString(" ")
	}
	out := strings.TrimRight(b.String(), " ")
	return out + spaces(maxInt(w-textWidth(out), 0))
}

// coverInto 把封面逐行拼到 dst 的右侧，供「左封面右信息」的卡片布局使用。
func joinCover(info []string, art []string, gap int) []string {
	rows := len(art)
	if len(info) > rows {
		rows = len(info)
	}
	out := make([]string, 0, rows)
	for i := 0; i < rows; i++ {
		left := ""
		if i < len(art) {
			left = art[i]
		}
		right := ""
		if i < len(info) {
			right = info[i]
		}
		out = append(out, left+spaces(gap)+right)
	}
	return out
}
