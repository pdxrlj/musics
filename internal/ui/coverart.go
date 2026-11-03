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

	"music_demo/internal/catalog"
	"music_demo/internal/store"
)

const (
	coverMaxBytes   = 12 << 20 // 封面图最大 12MB，超过就放弃
	coverTimeout    = 12 * time.Second
	coverCacheSize  = 64  // 渲染结果缓存条数，超出就整体丢弃
	coverImageLimit = 24  // 同时保留在内存里的封面图数量
	coverSharpen    = 0.8 // 缩略图反锐化强度，0 关掉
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

// coverBox 返回封面框内容：有真封面图时用半块字符画，否则用按来源生成的图样。
func (a *App) coverBox(song catalog.Song, w, h int) []string {
	img := a.coverImages[song.Key()]
	if a.coverOff || img == nil || w < 9 || h < 5 {
		return cover(song.SourceID, w, h)
	}

	cacheKey := song.Key() + "|" + strconv.Itoa(w) + "x" + strconv.Itoa(h)
	if lines, ok := a.coverLines[cacheKey]; ok {
		return lines
	}
	lines := renderCoverBox(img, w, h)
	if len(lines) == 0 {
		return cover(song.SourceID, w, h)
	}
	if len(a.coverLines) >= coverCacheSize {
		a.coverLines = make(map[string][]string, coverCacheSize)
	}
	a.coverLines[cacheKey] = lines
	return lines
}

// renderCoverBox 把图片装进与字符封面一致的圆角框。
func renderCoverBox(img image.Image, w, h int) []string {
	innerW, innerH := w-2, h-2
	rows := renderCoverImage(img, innerW, innerH)
	if len(rows) == 0 {
		return nil
	}

	lines := make([]string, 0, h)
	lines = append(lines, "╭"+strings.Repeat("─", innerW)+"╮")
	for _, row := range rows {
		lines = append(lines, "│"+row+"│")
	}
	lines = append(lines, "╰"+strings.Repeat("─", innerW)+"╯")
	return lines
}

// renderCoverImage 按字符格重采样图片：一个字符格 = 上下两个像素（「▀」的前景/背景色），
// 采样后做一次轻度锐化。
func renderCoverImage(img image.Image, cols, rows int) []string {
	if img == nil || cols < 1 || rows < 1 {
		return nil
	}
	if b := img.Bounds(); b.Dx() <= 0 || b.Dy() <= 0 {
		return nil
	}

	grid := sampleGrid(img, cols, rows*2)
	out := make([]string, 0, rows)
	for row := 0; row < rows; row++ {
		var sb strings.Builder
		sb.Grow(cols * 24)
		for col := 0; col < cols; col++ {
			top := grid[(row*2)*cols+col]
			bottom := grid[(row*2+1)*cols+col]
			fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
				roundByte(top[0]), roundByte(top[1]), roundByte(top[2]),
				roundByte(bottom[0]), roundByte(bottom[1]), roundByte(bottom[2]))
		}
		sb.WriteString("\x1b[0m")
		out = append(out, sb.String())
	}
	return out
}

// sampleGrid 把图片采样成 cols×rows 的浮点像素（行主序）并锐化。
func sampleGrid(img image.Image, cols, rows int) [][3]float64 {
	grid := make([][3]float64, cols*rows)
	if img == nil || cols < 1 || rows < 1 {
		return grid
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return grid
	}
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			c := averageColor(img, bounds, x, cols, y, rows)
			grid[y*cols+x] = [3]float64{float64(c[0]), float64(c[1]), float64(c[2])}
		}
	}
	sharpenGrid(grid, cols, rows, coverSharpen)
	return grid
}

// sharpenGrid 做一遍 3x3 反锐化掩模，弥补缩小过程中被抹掉的细节。
func sharpenGrid(px [][3]float64, cols, rows int, amount float64) {
	if amount <= 0 || cols < 3 || rows < 3 {
		return
	}
	blurred := make([][3]float64, len(px))
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			var sum [3]float64
			n := 0.0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= cols || ny >= rows {
						continue
					}
					c := px[ny*cols+nx]
					sum[0] += c[0]
					sum[1] += c[1]
					sum[2] += c[2]
					n++
				}
			}
			blurred[y*cols+x] = [3]float64{sum[0] / n, sum[1] / n, sum[2] / n}
		}
	}
	for i := range px {
		for k := 0; k < 3; k++ {
			px[i][k] = clampFloat(px[i][k]+amount*(px[i][k]-blurred[i][k]), 0, 255)
		}
	}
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

// averageColor 取源图矩形区域的平均色，缩小时比直接取样干净。
func averageColor(img image.Image, bounds image.Rectangle, cx, cw, cy, ch int) [3]uint8 {
	srcW, srcH := bounds.Dx(), bounds.Dy()
	x0 := bounds.Min.X + cx*srcW/cw
	x1 := bounds.Min.X + (cx+1)*srcW/cw
	if x1 <= x0 {
		x1 = x0 + 1
	}
	y0 := bounds.Min.Y + cy*srcH/ch
	y1 := bounds.Min.Y + (cy+1)*srcH/ch
	if y1 <= y0 {
		y1 = y0 + 1
	}

	var r, g, b, n uint64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			pr, pg, pb, _ := img.At(x, y).RGBA()
			r += uint64(pr)
			g += uint64(pg)
			b += uint64(pb)
			n++
		}
	}
	if n == 0 {
		return [3]uint8{}
	}
	return [3]uint8{uint8(r / n >> 8), uint8(g / n >> 8), uint8(b / n >> 8)}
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
