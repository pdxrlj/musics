// Command demo 演示 music-lib 的搜索与取流，结果按表格打印。
// 运行：go run ./cmd/demo
package main

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/kugou"
	"github.com/guohuiyuan/music-lib/model"
)

// 搜索最多尝试次数：酷狗对部分来源 IP 会返回空列表，需要重试命中可用 IP 段。
const searchTries = 4

// 表格列定义：标题与显示宽度（中文按 2 列计）。
var songColumns = []struct {
	title string
	width int
	right bool // 数字列右对齐
}{
	{"#", 3, true},
	{"歌名", 26, false},
	{"歌手", 14, false},
	{"专辑", 18, false},
	{"时长", 6, true},
	{"大小", 9, true},
	{"码率", 10, true},
}

func main() {
	const keyword = "周杰伦"

	songs, err := searchSongs(keyword, searchTries)
	if err != nil {
		log.Fatal(err)
	}
	if len(songs) == 0 {
		fmt.Printf("没有找到与「%s」相关的歌曲（已重试 %d 次，酷狗可能正在限流，请稍后再试）\n", keyword, searchTries)
		return
	}

	printSongs(keyword, songs)

	song := &songs[0]
	fmt.Printf("\n正在解析下载地址: %s (%s · %s)\n", song.Display(), song.FormatDuration(), song.FormatBitrate())

	url, err := kugou.GetDownloadURL(song)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("下载地址: %s\n", url)
}

// searchSongs 带退避重试的搜索。
// music-lib 会伪造随机 IP 头，酷狗对部分 IP 段返回 200 + 空列表且不算错误，
// 因此这里以「拿到歌曲」为成功条件重试。
func searchSongs(keyword string, tries int) ([]model.Song, error) {
	var lastErr error
	for i := 1; i <= tries; i++ {
		songs, err := kugou.Search(keyword)
		if err == nil && len(songs) > 0 {
			return songs, nil
		}
		lastErr = err

		if i < tries {
			if err != nil {
				fmt.Printf("搜索失败: %v，准备重试（%d/%d）...\n", err, i, tries)
			} else {
				fmt.Printf("接口返回空结果（来源 IP 被过滤或限流），准备重试（%d/%d）...\n", i, tries)
			}
			time.Sleep(time.Duration(i) * 600 * time.Millisecond)
		}
	}
	return nil, lastErr
}

// printSongs 以表格形式输出搜索结果
func printSongs(keyword string, songs []model.Song) {
	width := totalWidth()

	printTitle(fmt.Sprintf("酷狗音乐 · 搜索「%s」 · 共 %d 首", keyword, len(songs)), width)
	printRow(songTitles())
	fmt.Println(strings.Repeat("─", width))
	for i := range songs {
		printRow(songCells(i, &songs[i]))
	}
	fmt.Println(strings.Repeat("─", width))
}

func songTitles() []string {
	titles := make([]string, len(songColumns))
	for i, col := range songColumns {
		titles[i] = col.title
	}
	return titles
}

func songCells(index int, song *model.Song) []string {
	return []string{
		strconv.Itoa(index + 1),
		song.Name,
		song.Artist,
		song.Album,
		song.FormatDuration(),
		song.FormatSize(),
		song.FormatBitrate(),
	}
}

// printRow 按列宽输出一行，自动对齐与截断
func printRow(cells []string) {
	var b strings.Builder
	b.WriteString("  ")
	for i, cell := range cells {
		col := songColumns[i]
		if i > 0 {
			b.WriteString("  ")
		}
		if col.right {
			b.WriteString(padLeft(cell, col.width))
		} else {
			b.WriteString(padRight(cell, col.width))
		}
	}
	fmt.Println(strings.TrimRight(b.String(), " "))
}

func printTitle(title string, width int) {
	fmt.Println(title)
	fmt.Println(strings.Repeat("─", width))
}

func totalWidth() int {
	width := 2
	for i, col := range songColumns {
		if i > 0 {
			width += 2
		}
		width += col.width
	}
	return width
}

func padRight(s string, width int) string {
	s = truncate(s, width)
	return s + strings.Repeat(" ", width-stringWidth(s))
}

func padLeft(s string, width int) string {
	s = truncate(s, width)
	return strings.Repeat(" ", width-stringWidth(s)) + s
}

// truncate 按显示宽度截断，超出部分用省略号替代
func truncate(s string, width int) string {
	if stringWidth(s) <= width {
		return s
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := runeWidth(r)
		if used+rw > width-1 {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	b.WriteString("…")
	return b.String()
}

func stringWidth(s string) int {
	width := 0
	for _, r := range s {
		width += runeWidth(r)
	}
	return width
}

// runeWidth 估算字符在终端中的显示宽度：中日韩等全角字符占 2 列
func runeWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 0x20: // 控制字符
		return 0
	case r >= 0x1100 && r <= 0x115f, // 谚文字母
		r == 0x2329, r == 0x232a,
		r >= 0x2e80 && r <= 0xa4cf && r != 0x303f, // CJK 部首、假名、汉字
		r >= 0xac00 && r <= 0xd7a3,                // 谚文音节
		r >= 0xf900 && r <= 0xfaff,                // CJK 兼容汉字
		r >= 0xfe10 && r <= 0xfe19,                // 竖排标点
		r >= 0xfe30 && r <= 0xfe6f,                // CJK 兼容形式
		r >= 0xff00 && r <= 0xff60,                // 全角 ASCII
		r >= 0xffe0 && r <= 0xffe6,                // 全角符号
		r >= 0x1f300 && r <= 0x1f64f,              // 表情符号
		r >= 0x20000 && r <= 0x3fffd:              // CJK 扩展区
		return 2
	}
	return 1
}
