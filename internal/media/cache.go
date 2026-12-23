package media

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const audioUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"

// bilibili 的音频 CDN 会校验 Referer，不带就会被 403。
var audioReferers = map[string]string{
	"bilivideo.com": "https://www.bilibili.com/",
	"bilivideo.cn":  "https://www.bilibili.com/",
	"bilibili.com":  "https://www.bilibili.com/",
}

var audioClient = &http.Client{Timeout: 3 * time.Minute}

// audioHeaders 返回下载音频时需要附带的请求头。
func audioHeaders(rawURL string) map[string]string {
	headers := map[string]string{"User-Agent": audioUserAgent}
	u, err := url.Parse(rawURL)
	if err != nil {
		return headers
	}
	host := strings.ToLower(u.Hostname())
	for suffix, referer := range audioReferers {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			headers["Referer"] = referer
			break
		}
	}
	return headers
}

// Cache 把在线音频落盘到缓存目录，本地播放才有精确时长与 seek。
type Cache struct {
	dir     string
	maxKeep int
}

// NewCache 创建缓存目录，maxKeep 为最多保留的文件数（超出后按最近使用时间清理）。
func NewCache(dir string, maxKeep int) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建音频缓存目录失败: %w", err)
	}
	if maxKeep <= 0 {
		maxKeep = 20
	}
	c := &Cache{dir: dir, maxKeep: maxKeep}
	c.sweep()
	return c, nil
}

// Dir 返回缓存目录。
func (c *Cache) Dir() string { return c.dir }

// Fetch 下载 url 到缓存并返回本地路径，已缓存时直接复用。
func (c *Cache) Fetch(ctx context.Context, url, ext string) (string, error) {
	return c.FetchProgress(ctx, url, ext, nil)
}

// FetchProgress 与 Fetch 相同，但会在下载过程中回调字节进度（total 未知时为 0）。
func (c *Cache) FetchProgress(ctx context.Context, url, ext string, onProgress func(done, total int64)) (string, error) {
	return c.FetchKeyed(ctx, "", url, ext, onProgress)
}

// FetchKeyed 与 FetchProgress 相同，但用 key（通常是歌曲标识）而不是地址来命名缓存文件：
// 同一首歌重新解析后播放地址变了，也能命中同一份缓存，不会重复下载。
func (c *Cache) FetchKeyed(ctx context.Context, key, url, ext string, onProgress func(done, total int64)) (string, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return "", fmt.Errorf("播放地址为空")
	}
	ext = normalizeExt(ext, url)
	path := c.pathFor(key, url, ext)

	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		// 刷新修改时间，让最近播放过的文件不被优先清理。
		_ = os.Chtimes(path, time.Now(), time.Now())
		if onProgress != nil {
			onProgress(info.Size(), info.Size())
		}
		return path, nil
	}
	if err := c.download(ctx, url, path, onProgress); err != nil {
		return "", err
	}
	c.sweep()
	return path, nil
}

// pathFor 按歌曲键（优先）或地址生成缓存文件路径。
func (c *Cache) pathFor(key, url, ext string) string {
	name := cacheKey(url)
	if key = strings.TrimSpace(key); key != "" {
		name = cacheKey("song:" + key)
	}
	return filepath.Join(c.dir, name+"."+normalizeExt(ext, url))
}

// Lookup 查找歌曲是否已有完整缓存；命中时刷新访问时间并返回路径。
func (c *Cache) Lookup(key, ext string) (string, bool) {
	if c == nil || strings.TrimSpace(key) == "" {
		return "", false
	}
	path := c.pathFor(key, "", ext)
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 {
		return "", false
	}
	_ = os.Chtimes(path, time.Now(), time.Now())
	return path, true
}

// PathForKey 返回歌曲缓存最终文件路径（不检查文件是否存在）。
func (c *Cache) PathForKey(key, ext string) string {
	if c == nil || strings.TrimSpace(key) == "" {
		return ""
	}
	return c.pathFor(key, "", ext)
}

// CacheStats 是音频缓存的统计信息，供设置页展示。
type CacheStats struct {
	Dir     string
	Files   int
	Bytes   int64
	MaxKeep int
}

// Stats 统计缓存目录里的文件数与总大小。
func (c *Cache) Stats() (CacheStats, error) {
	if c == nil {
		return CacheStats{}, nil
	}
	stats := CacheStats{Dir: c.dir, MaxKeep: c.maxKeep}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return stats, nil
		}
		return stats, fmt.Errorf("读取音频缓存目录失败: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		stats.Files++
		stats.Bytes += info.Size()
	}
	return stats, nil
}

// Clear 清空缓存目录里的音频文件。
func (c *Cache) Clear() error {
	if c == nil {
		return nil
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取音频缓存目录失败: %w", err)
	}
	var firstErr error
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, entry.Name())); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("删除缓存文件 %s 失败: %w", entry.Name(), err)
		}
	}
	return firstErr
}

func (c *Cache) download(ctx context.Context, url, path string, onProgress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("构建下载请求失败: %w", err)
	}
	for key, value := range audioHeaders(url) {
		req.Header.Set(key, value)
	}

	resp, err := audioClient.Do(req)
	if err != nil {
		return fmt.Errorf("下载音频失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载音频失败: HTTP %d", resp.StatusCode)
	}

	tmp := path + ".part"
	file, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("创建缓存文件失败: %w", err)
	}
	total := resp.ContentLength
	var reader io.Reader = resp.Body
	if onProgress != nil {
		reader = &progressReader{inner: resp.Body, total: total, onProgress: onProgress}
	}
	if _, err := io.Copy(file, reader); err != nil {
		file.Close()
		os.Remove(tmp)
		return fmt.Errorf("写入缓存文件失败: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("写入缓存文件失败: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("保存缓存文件失败: %w", err)
	}
	return nil
}

// sweep 清理超出上限的旧文件。
func (c *Cache) sweep() {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type fileInfo struct {
		path    string
		modTime time.Time
	}
	var files []fileInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, fileInfo{path: filepath.Join(c.dir, entry.Name()), modTime: info.ModTime()})
	}
	if len(files) <= c.maxKeep {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modTime.Before(files[j].modTime) })
	for _, f := range files[:len(files)-c.maxKeep] {
		_ = os.Remove(f.path)
	}
}

func cacheKey(url string) string {
	sum := sha1.Sum([]byte(url))
	return hex.EncodeToString(sum[:])
}

// progressReader 限频回调下载进度，避免每读一次就通知 UI。
type progressReader struct {
	inner      io.Reader
	done       int64
	total      int64
	onProgress func(done, total int64)
	last       time.Time
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.inner.Read(p)
	r.done += int64(n)
	if r.onProgress != nil && time.Since(r.last) > 120*time.Millisecond {
		r.last = time.Now()
		r.onProgress(r.done, r.total)
	}
	if err == io.EOF && r.onProgress != nil {
		r.onProgress(r.done, r.total)
	}
	return n, err
}

var supportedExts = map[string]bool{
	"mp3": true, "flac": true, "wav": true, "ogg": true,
}

func normalizeExt(ext, url string) string {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	if ext != "" {
		return ext
	}
	if idx := strings.LastIndex(url, "?"); idx >= 0 {
		url = url[:idx]
	}
	if i := strings.LastIndex(url, "."); i >= 0 && i < len(url)-1 {
		candidate := strings.ToLower(url[i+1:])
		if len(candidate) <= 4 {
			return candidate
		}
	}
	return "mp3"
}
