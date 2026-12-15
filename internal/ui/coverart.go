package ui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"music_demo/internal/catalog"
	"music_demo/internal/store"
)

const (
	coverMaxBytes   = 12 << 20 // 封面图最大 12MB，超过就放弃
	coverTimeout    = 12 * time.Second
	coverCacheSize  = 64 // 渲染结果缓存条数，超出就整体丢弃
	coverImageLimit = 24 // 同时保留在内存里的封面图数量
)

// SetCoverArt 控制是否上网取真实专辑封面，关掉后只用按来源生成的字符封面。
func (a *App) SetCoverArt(enabled bool) {
	a.coverOff = !enabled
	if enabled {
		return
	}
	a.coverImages = map[string]image.Image{}
	a.coverLines = map[string][]string{}
}

// coverMsg 是异步取回封面图的结果，失败时静默退回字符封面。
type coverMsg struct {
	key string
	img image.Image
}

// loadCoverCmd 异步下载并解码封面图，同一首歌只发一次请求。
func (a *App) loadCoverCmd(song catalog.Song) tea.Cmd {
	if a.coverOff {
		return nil
	}
	key := song.Key()
	url := strings.TrimSpace(song.Cover)
	if url == "" || a.coverImages[key] != nil || a.coverTried[key] {
		return nil
	}
	a.coverTried[key] = true
	dir := a.coverDir
	return func() tea.Msg {
		img, err := fetchCover(url, dir)
		if err != nil {
			return coverMsg{key: key}
		}
		return coverMsg{key: key, img: img}
	}
}

// loadURLCoverCmd 异步下载任意封面 URL（榜单封面、歌单封面）并按 key 缓存。
// 与 loadCoverCmd 共用 coverImages / coverTried，同一个 key 只请求一次。
func (a *App) loadURLCoverCmd(url, key string) tea.Cmd {
	if a.coverOff || a.imgProto == imgOff {
		return nil
	}
	url = strings.TrimSpace(url)
	if url == "" || key == "" || a.coverImages[key] != nil || a.coverTried[key] {
		return nil
	}
	a.coverTried[key] = true
	dir := a.coverDir
	return func() tea.Msg {
		img, err := fetchCover(url, dir)
		if err != nil {
			return coverMsg{key: key}
		}
		return coverMsg{key: key, img: img}
	}
}

// hasCover 判断某个 key 是否已经有可用的真实封面图。
func (a *App) hasCover(key string) bool {
	if a.coverOff || a.imgProto == imgOff {
		return false
	}
	return a.coverImages[key] != nil
}

// thumb 返回 w×h 的小尺寸缩略图：有真实封面时按当前协议渲染（Kitty 高清图或象限块），
// 否则退回字符封面。
func (a *App) thumb(key, sourceID string, w, h int) []string {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if !a.hasCover(key) {
		if w < 9 || h < 3 {
			return miniCover(sourceID, w, h)
		}
		return cover(sourceID, w, h)
	}
	if a.imgProto == imgKitty {
		return a.kittyThumb(key, w, h)
	}
	cacheKey := "thumb:" + key + "|" + strconv.Itoa(w) + "x" + strconv.Itoa(h)
	if lines, ok := a.coverLines[cacheKey]; ok {
		return lines
	}
	lines := renderQuadrant(a.coverImages[key], w, h)
	if len(lines) != h {
		if w < 9 || h < 3 {
			return miniCover(sourceID, w, h)
		}
		return cover(sourceID, w, h)
	}
	for i := range lines {
		lines[i] = padStyled(lines[i], w)
	}
	if len(a.coverLines) >= coverCacheSize {
		a.coverLines = make(map[string][]string, coverCacheSize)
	}
	a.coverLines[cacheKey] = lines
	return lines
}

// miniCover 为很小尺寸（如侧栏 6×3、歌单卡片 9×3）画一个按来源配色的迷你封面块。
func miniCover(sourceID string, w, h int) []string {
	if w < 1 || h < 1 {
		return nil
	}
	p := paletteFor(sourceID)
	edge := lipgloss.NewStyle().Foreground(p.fg)
	fill := lipgloss.NewStyle().Foreground(p.fg).Background(p.bg)
	out := make([]string, 0, h)
	if h == 1 {
		return []string{fill.Render(spaces(w))}
	}
	for i := 0; i < h; i++ {
		switch i {
		case 0:
			if w < 2 {
				out = append(out, edge.Render("─"))
			} else {
				out = append(out, edge.Render("╭"+strings.Repeat("─", w-2)+"╮"))
			}
		case h - 1:
			if w < 2 {
				out = append(out, edge.Render("─"))
			} else {
				out = append(out, edge.Render("╰"+strings.Repeat("─", w-2)+"╯"))
			}
		default:
			if w < 2 {
				out = append(out, fill.Render(" "))
			} else {
				out = append(out, edge.Render("│")+fill.Render(spaces(w-2))+edge.Render("│"))
			}
		}
	}
	return out
}

// roundByte 把 0~255 的浮点颜色转成字节。
func roundByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

// coverCacheDir 把封面缓存放在数据库同级目录下，清缓存时一起管。
func coverCacheDir(st *store.Store) string {
	if st == nil {
		return ""
	}
	dir := filepath.Dir(st.Path())
	if dir == "" || dir == "." {
		return ""
	}
	return filepath.Join(dir, "covers")
}

// fetchCover 抓取封面图，同一首歌重复打开页面时直接用磁盘缓存。
func fetchCover(url, dir string) (image.Image, error) {
	raw, err := readCoverCache(dir, url)
	if err != nil || len(raw) == 0 {
		raw, err = downloadCover(url)
		if err != nil {
			return nil, err
		}
		writeCoverCache(dir, url, raw)
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("解码封面失败: %w", err)
	}
	return img, nil
}

func downloadCover(url string) ([]byte, error) {
	client := &http.Client{Timeout: coverTimeout}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// 部分平台会校验 Referer，缺失时直接返回 403。
	req.Header.Set("User-Agent", "Mozilla/5.0 (music-tui)")
	req.Header.Set("Referer", refererFor(url))

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载封面失败: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, coverMaxBytes))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("封面内容为空")
	}
	return raw, nil
}

// refererFor 按封面域名挑一个 Referer，够用即可。
func refererFor(url string) string {
	switch {
	case strings.Contains(url, "gtimg.cn"), strings.Contains(url, "qq.com"):
		return "https://y.qq.com/"
	case strings.Contains(url, "126.net"), strings.Contains(url, "163.com"):
		return "https://music.163.com/"
	case strings.Contains(url, "kugou.com"):
		return "https://www.kugou.com/"
	case strings.Contains(url, "kuwo.cn"):
		return "https://www.kuwo.cn/"
	case strings.Contains(url, "migu.cn"):
		return "https://music.migu.cn/"
	default:
		return "https://www.bilibili.com/"
	}
}

// coverCachePath 把 URL 映射成缓存文件路径；目录不可用时返回空串。
func coverCachePath(dir, url string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	var h uint64 = 1469598103934665603
	for i := 0; i < len(url); i++ {
		h ^= uint64(url[i])
		h *= 1099511628211
	}
	return filepath.Join(dir, fmt.Sprintf("%016x.img", h))
}

func readCoverCache(dir, url string) ([]byte, error) {
	path := coverCachePath(dir, url)
	if path == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(path)
}

func writeCoverCache(dir, url string, raw []byte) {
	path := coverCachePath(dir, url)
	if path == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0o644)
}
