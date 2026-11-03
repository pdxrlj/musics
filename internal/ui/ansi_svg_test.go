package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// 这里把 View 输出的 ANSI 帧还原成格子再画成 SVG，
// 用来生成 README 里的界面截图，不参与程序运行。

// shotCell 是一个字符格及其样式。
type shotCell struct {
	rune    rune
	width   int
	fg, bg  string
	bold    bool
	faint   bool
	italic  bool
	under   bool
	reverse bool
}

// parseShotFrame 把 ANSI 帧解析成 rows×cols 的格子，超出部分丢弃。
func parseShotFrame(frame string, cols, rows int) [][]shotCell {
	grid := make([][]shotCell, rows)
	for y := range grid {
		grid[y] = make([]shotCell, cols)
		for x := range grid[y] {
			grid[y][x] = shotCell{rune: ' ', width: 1}
		}
	}

	var cur shotCell
	x, y := 0, 0
	for i := 0; i < len(frame); {
		if frame[i] == '\x1b' && i+1 < len(frame) && frame[i+1] == '[' {
			end := i + 2
			for end < len(frame) && (frame[end] < 0x40 || frame[end] > 0x7e) {
				end++
			}
			if end >= len(frame) {
				break
			}
			if frame[end] == 'm' {
				applyShotSGR(&cur, frame[i+2:end])
			}
			i = end + 1
			continue
		}

		r, size := utf8.DecodeRuneInString(frame[i:])
		i += size
		switch r {
		case '\n':
			y++
			x = 0
			continue
		case '\r':
			x = 0
			continue
		}
		w := ansi.StringWidth(string(r))
		if w <= 0 {
			continue
		}
		if y >= 0 && y < rows && x >= 0 && x+w <= cols {
			c := cur
			c.rune, c.width = r, w
			grid[y][x] = c
			for k := 1; k < w; k++ {
				grid[y][x+k] = shotCell{}
			}
		}
		x += w
	}
	return grid
}

// applyShotSGR 把一条 SGR 参数作用到样式上。
func applyShotSGR(c *shotCell, params string) {
	if params == "" {
		*c = shotCell{}
		return
	}
	fields := strings.Split(params, ";")
	for i := 0; i < len(fields); i++ {
		n, err := strconv.Atoi(fields[i])
		if err != nil {
			continue
		}
		switch {
		case n == 0:
			*c = shotCell{}
		case n == 1:
			c.bold = true
		case n == 2:
			c.faint = true
		case n == 3:
			c.italic = true
		case n == 4:
			c.under = true
		case n == 7:
			c.reverse = true
		case n == 22:
			c.bold, c.faint = false, false
		case n == 23:
			c.italic = false
		case n == 24:
			c.under = false
		case n == 27:
			c.reverse = false
		case n >= 30 && n <= 37:
			c.fg = shotBasicColor(n - 30)
		case n == 38, n == 48:
			var hex string
			hex, i = shotExtColor(fields, i)
			if n == 38 {
				c.fg = hex
			} else {
				c.bg = hex
			}
		case n == 39:
			c.fg = ""
		case n >= 40 && n <= 47:
			c.bg = shotBasicColor(n - 40)
		case n == 49:
			c.bg = ""
		case n >= 90 && n <= 97:
			c.fg = shotBasicColor(n - 90 + 8)
		case n >= 100 && n <= 107:
			c.bg = shotBasicColor(n - 100 + 8)
		}
	}
}

// shotExtColor 解析 38/48 后面的 "5;n" 或 "2;r;g;b"，返回新下标。
func shotExtColor(fields []string, i int) (string, int) {
	next := func(k int) (int, bool) {
		if k >= len(fields) {
			return 0, false
		}
		v, err := strconv.Atoi(fields[k])
		return v, err == nil
	}
	mode, ok := next(i + 1)
	if !ok {
		return "", len(fields)
	}
	switch mode {
	case 5:
		n, ok := next(i + 2)
		if !ok {
			return "", len(fields)
		}
		return shot256Color(n), i + 2
	case 2:
		r, ok1 := next(i + 2)
		g, ok2 := next(i + 3)
		b, ok3 := next(i + 4)
		if !ok1 || !ok2 || !ok3 {
			return "", len(fields)
		}
		return fmt.Sprintf("#%02x%02x%02x", r, g, b), i + 4
	}
	return "", i + 1
}

func shotBasicColor(n int) string {
	palette := [16]string{
		"#000000", "#cd3131", "#0dbc79", "#e5e510",
		"#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5",
		"#666666", "#f14c4c", "#23d18b", "#f5f543",
		"#3b8eea", "#d670d6", "#29b8db", "#ffffff",
	}
	if n < 0 || n >= len(palette) {
		return ""
	}
	return palette[n]
}

// shot256Color 把 xterm 256 色号换算成 #rrggbb。
func shot256Color(n int) string {
	switch {
	case n < 16:
		return shotBasicColor(n)
	case n < 232:
		n -= 16
		steps := [6]int{0, 95, 135, 175, 215, 255}
		return fmt.Sprintf("#%02x%02x%02x", steps[n/36], steps[(n/6)%6], steps[n%6])
	case n < 256:
		v := 8 + (n-232)*10
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
	return ""
}

// shotSVG 把格子画成 SVG，每个字符按等宽格子定位，宽字符占两格。
func shotSVG(grid [][]shotCell, cellW, cellH int, background string) string {
	rows := len(grid)
	cols := 0
	if rows > 0 {
		cols = len(grid[0])
	}
	width, height := cols*cellW, rows*cellH

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" `+
		`font-family="'Cascadia Mono','Consolas','Microsoft YaHei',monospace">`+"\n", width, height, width, height)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" fill="%s"/>`+"\n", background)

	for y, row := range grid {
		for x := 0; x < len(row); x++ {
			c := row[x]
			if c.width <= 0 || c.bg == "" {
				continue
			}
			span := c.width
			for x+span < len(row) && row[x+span].width > 0 && row[x+span].bg == c.bg {
				span += row[x+span].width
			}
			_, bg := shotColors(c)
			fmt.Fprintf(&b, "<rect x=\"%d\" y=\"%d\" width=\"%d\" height=\"%d\" fill=\"%s\"/>\n",
				x*cellW, y*cellH, span*cellW, cellH, bg)
			x += span - 1
		}
		for x, c := range row {
			if c.width <= 0 || c.rune == ' ' || c.rune == 0 {
				continue
			}
			fg, _ := shotColors(c)
			fmt.Fprintf(&b, "<text x=\"%d\" y=\"%d\" fill=\"%s\" textLength=\"%d\" lengthAdjust=\"spacingAndGlyphs\" font-size=\"%d\"",
				x*cellW, y*cellH+cellH*3/4, fg, c.width*cellW, cellH*4/5)
			if c.bold {
				b.WriteString(` font-weight="700"`)
			}
			if c.faint {
				b.WriteString(` opacity="0.62"`)
			}
			if c.italic {
				b.WriteString(` font-style="italic"`)
			}
			if c.under {
				b.WriteString(` text-decoration="underline"`)
			}
			if c.reverse {
				b.WriteString(` text-decoration="none"`)
			}
			fmt.Fprintf(&b, ">%s</text>\n", shotEscape(c.rune))
		}
	}
	b.WriteString("</svg>\n")
	return b.String()
}

// shotColors 返回前景与背景色，reverse 时两者互换。
func shotColors(c shotCell) (fg, bg string) {
	fg, bg = c.fg, c.bg
	if c.reverse {
		fg, bg = bg, fg
	}
	if fg == "" {
		fg = "#e6e6e6"
	}
	return fg, bg
}

func shotEscape(r rune) string {
	switch r {
	case '&':
		return "&amp;"
	case '<':
		return "&lt;"
	case '>':
		return "&gt;"
	case '"':
		return "&quot;"
	case '\'':
		return "&apos;"
	}
	return string(r)
}
