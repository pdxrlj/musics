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

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"music_demo/internal/catalog"
	"music_demo/internal/store"
)

const (
	coverMaxBytes   = 12 << 20 // 封面图最大 12MB，超过就放弃
	coverTimeout    = 12 * time.Second
	coverCacheSize  = 64               // 渲染结果缓存条数，超出就整体丢弃
	coverImageLimit = 64               // 同时保留在内存里的封面图数量，超出按最久未用淘汰
	coverMaxSide    = 384              // 解码后缩到的最大边长：封面最大显示约 288px，够用且省内存
	coverRetryGap   = 20 * time.Second // 下载失败后再次尝试的间隔（只对仍在屏幕上的封面重试）
)

// coverWant 是当前屏幕上一张待显示的封面：地址与缓存键。
type coverWant struct {
	url string
	key string
}

// SetCoverArt 控制是否上网取真实专辑封面，关掉后只用按来源生成的字符封面。
func (a *App) SetCoverArt(enabled bool) {
	a.coverOff = !enabled
	if enabled {
		return
	}
	a.coverImages = map[string]image.Image{}
	a.coverLines = map[string][]string{}
	a.coverTried = map[string]bool{}
	a.coverFailAt = map[string]time.Time{}
	a.itermB64 = nil
	a.setOverlaySeq("")
}

// coverMsg 是异步取回封面图的结果，失败时静默退回字符封面。
type coverMsg struct {
	key string
	img image.Image
}

// coverLoadable 判断某个键现在是否该发起封面请求：
// 已加载、正在请求中、或刚失败还在冷却期都跳过。
func (a *App) coverLoadable(key string) bool {
	if key == "" || a.coverImages[key] != nil || a.coverTried[key] {
		return false
	}
	if at, ok := a.coverFailAt[key]; ok && a.nowTime().Sub(at) < coverRetryGap {
		return false
	}
	return true
}

// rememberCoverURL 记下封面键对应的地址，供屏幕上的封面缺图时补拉。
func (a *App) rememberCoverURL(key, url string) {
	if key == "" || url == "" {
		return
	}
	if a.coverURLs == nil {
		a.coverURLs = map[string]string{}
	}
	a.coverURLs[key] = url
}

// noteCoverWant 记录本帧屏幕上正在显示的封面槽位（缺图时才需要补拉）。
// 由各渲染函数在画封面时调用，handleTick 会为其中还没加载成功的发起请求。
func (a *App) noteCoverWant(key string) {
	if key == "" || a.coverURLs[key] == "" {
		return
	}
	for _, w := range a.visibleCovers {
		if w.key == key {
			return
		}
	}
	a.visibleCovers = append(a.visibleCovers, coverWant{url: a.coverURLs[key], key: key})
}

// ensureVisibleCoversCmd 为屏幕上缺图的封面发起加载：滚动出来的歌单卡片、
// 缓存淘汰掉的封面、或上次下载失败冷却已过的封面都会在这里自动补上。
func (a *App) ensureVisibleCoversCmd() tea.Cmd {
	if a.coverOff || a.imgProto == imgOff {
		return nil
	}
	var cmds []tea.Cmd
	for _, w := range a.visibleCovers {
		if cmd := a.loadURLCoverCmd(w.url, w.key); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// putCoverImage 存入解码好的封面图；超过上限时按最久未使用的顺序逐个淘汰，
// 不再整体清空（整体清空会把当前屏幕上的封面也一起抹掉，看起来就是封面突然不显示了）。
func (a *App) putCoverImage(key string, img image.Image) {
	if a.coverImages == nil {
		a.coverImages = map[string]image.Image{}
	}
	if a.coverUse == nil {
		a.coverUse = map[string]int64{}
	}
	a.coverImages[key] = img
	a.touchCover(key)
	for len(a.coverImages) > coverImageLimit {
		old := ""
		for k := range a.coverImages {
			if k == key {
				continue
			}
			if old == "" || a.coverUse[k] < a.coverUse[old] {
				old = k
			}
		}
		if old == "" {
			break
		}
		delete(a.coverImages, old)
		delete(a.coverUse, old)
		for ck := range a.coverLines {
			if strings.HasPrefix(ck, "thumb:"+old+"|") {
				delete(a.coverLines, ck)
			}
		}
	}
}

// touchCover 标记封面最近被使用（显示或写入），淘汰时优先保留。
func (a *App) touchCover(key string) {
	if key == "" {
		return
	}
	a.coverClock++
	if a.coverUse == nil {
		a.coverUse = map[string]int64{}
	}
	a.coverUse[key] = a.coverClock
}

// loadCoverCmd 异步下载并解码歌曲封面，同一首歌同一时间只发一次请求。
func (a *App) loadCoverCmd(song catalog.Song) tea.Cmd {
	if a.coverOff {
		return nil
	}
	key := song.Key()
	url := strings.TrimSpace(song.Cover)
	if url == "" {
		return nil
	}
	a.rememberCoverURL(key, url)
	return a.loadURLCoverCmd(url, key)
}

// loadURLCoverCmd 异步下载任意封面 URL（歌曲、榜单、歌单）并按 key 缓存。
func (a *App) loadURLCoverCmd(url, key string) tea.Cmd {
	if a.coverOff || a.imgProto == imgOff {
		return nil
	}
	url = strings.TrimSpace(url)
	if url == "" || key == "" {
		return nil
	}
	a.rememberCoverURL(key, url)
	if !a.coverLoadable(key) {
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
	if a.coverImages[key] == nil {
		return false
	}
	a.touchCover(key)
	return true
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
		a.noteCoverWant(key)
		if w < 9 || h < 3 {
			return miniCover(sourceID, w, h)
		}
		return cover(sourceID, w, h)
	}
	if a.overlayArt() {
		return a.overlayThumb(key, w, h)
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
	return fitImage(img, coverMaxSide), nil
}

// fitImage 把图片等比缩到最长边不超过 maxSide（小图原样返回）。
// 封面最大只显示约 288px，提前缩好既省内存也让后续编码更快。
func fitImage(img image.Image, maxSide int) image.Image {
	if img == nil || maxSide < 1 {
		return img
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxSide && sh <= maxSide) {
		return img
	}
	nw, nh := maxSide, sh*maxSide/sw
	if sh > sw {
		nw, nh = sw*maxSide/sh, maxSide
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	if resized := resizeRGBA(img, nw, nh); resized != nil {
		return resized
	}
	return img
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
