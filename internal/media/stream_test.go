package media

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func wavBytes(t *testing.T, seconds int) []byte {
	t.Helper()
	path := writeTestWAV(t, seconds)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取测试 WAV 失败: %v", err)
	}
	return raw
}

// TestStreamSourceProgressiveAndCache 校验流式读取在服务端尚未发完时就能解码输出，
// 播放完成后完整缓存落盘。
func TestStreamSourceProgressiveAndCache(t *testing.T) {
	raw := wavBytes(t, 1)
	half := len(raw) / 2
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", itoaTest(len(raw)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw[:half])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(raw[half:])
	}))
	defer server.Close()

	cache, err := NewCache(t.TempDir(), 5)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	src := newStreamSource(server.URL+"/song.wav", "wav", time.Second, cache, "kugou|stream")
	if err := src.open(0); err != nil {
		t.Fatalf("打开流失败: %v", err)
	}
	<-started

	buf := make([][2]float64, 256)
	n, ok := src.Stream(buf)
	if n == 0 || !ok {
		t.Fatalf("服务端未发完时应已经能解码出采样，实际 n=%d ok=%v", n, ok)
	}
	if src.Len() != 44100 {
		t.Fatalf("总采样数应为 44100，实际 %d", src.Len())
	}

	close(release)
	drain := make([][2]float64, 2048)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		n, ok := src.Stream(drain)
		if n == 0 || !ok {
			break
		}
	}
	if err := src.Close(); err != nil {
		t.Fatalf("关闭流失败: %v", err)
	}

	path, hit := cache.Lookup("kugou|stream", "wav")
	if !hit {
		t.Fatal("流式播放完成后应写入完整缓存")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("读取缓存文件失败: %v", err)
	}
	if info.Size() != int64(len(raw)) {
		t.Fatalf("缓存文件大小应为 %d，实际 %d", len(raw), info.Size())
	}
}

// TestStreamSourceSeekRestartsStream 校验流式播放 Seek 会重新请求并定位到目标采样。
func TestStreamSourceSeekRestartsStream(t *testing.T) {
	raw := wavBytes(t, 1)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	cache, _ := NewCache(t.TempDir(), 5)
	src := newStreamSource(server.URL+"/song.wav", "wav", time.Second, cache, "kugou|seek")
	if err := src.open(0); err != nil {
		t.Fatalf("打开流失败: %v", err)
	}
	buf := make([][2]float64, 512)
	if n, ok := src.Stream(buf); n == 0 || !ok {
		t.Fatalf("读取采样失败: n=%d ok=%v", n, ok)
	}

	target := 22050
	if err := src.Seek(target); err != nil {
		t.Fatalf("Seek 失败: %v", err)
	}
	if src.Position() != target {
		t.Fatalf("Seek 后位置应为 %d，实际 %d", target, src.Position())
	}
	if n, ok := src.Stream(buf); n == 0 || !ok {
		t.Fatalf("Seek 后应继续解码，实际 n=%d ok=%v", n, ok)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("Seek 应重新发起一次请求，实际共请求 %d 次", got)
	}
	_ = src.Close()
}

// TestStreamSourceUnsupportedFormat 校验 m4a 等需要转码的格式会通知调用方回退缓存路径。
func TestStreamSourceUnsupportedFormat(t *testing.T) {
	raw := []byte("\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00M4A mp42isom")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	cache, _ := NewCache(t.TempDir(), 5)
	src := newStreamSource(server.URL+"/song.m4a", "m4a", time.Second, cache, "kugou|m4a")
	err := src.open(0)
	if !errors.Is(err, errStreamUnsupported) {
		t.Fatalf("应返回不支持流式的标记错误，实际 %v", err)
	}
	_ = src.Close()
	stats, _ := cache.Stats()
	if stats.Files != 0 {
		t.Fatalf("不支持的格式不应留下临时缓存文件，实际 %d 个", stats.Files)
	}
}

func itoaTest(v int) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// TestCacheStatsAndClear 校验缓存统计与清空，以及按歌曲键查找缓存路径。
func TestCacheStatsAndClear(t *testing.T) {
	dir := t.TempDir()
	cache, err := NewCache(dir, 10)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	path := cache.PathForKey("kugou|1", "mp3")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other.mp3"), []byte("1234567"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := cache.Lookup("kugou|1", "mp3"); !ok || got != path {
		t.Fatalf("应命中刚写入的缓存文件: %q ok=%v", got, ok)
	}
	if _, ok := cache.Lookup("missing", "mp3"); ok {
		t.Fatal("不存在的缓存不应命中")
	}
	stats, err := cache.Stats()
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if stats.Files != 2 || stats.Bytes != 12 || stats.MaxKeep != 10 || stats.Dir != dir {
		t.Fatalf("缓存统计不正确: %+v", stats)
	}
	if err := cache.Clear(); err != nil {
		t.Fatalf("清空缓存失败: %v", err)
	}
	stats, _ = cache.Stats()
	if stats.Files != 0 || stats.Bytes != 0 {
		t.Fatalf("清空后缓存应为空: %+v", stats)
	}
}

// TestPlayerStreamingToggleAndCacheOps 校验播放模式开关与缓存管理接口。
func TestPlayerStreamingToggleAndCacheOps(t *testing.T) {
	dir := t.TempDir()
	cache, _ := NewCache(dir, 3)
	p := NewPlayer(plainResolver{url: "http://x/a.mp3"}, cache, 0.5)
	if !p.Streaming() {
		t.Fatal("默认应启用流式播放")
	}
	p.SetStreaming(false)
	if p.Streaming() {
		t.Fatal("SetStreaming(false) 后应为缓存模式")
	}
	if p.CacheDir() != dir {
		t.Fatalf("缓存目录不正确: %q", p.CacheDir())
	}
	if err := os.WriteFile(filepath.Join(dir, "a.mp3"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	stats, err := p.CacheStats()
	if err != nil || stats.Files != 1 || stats.Bytes != 3 {
		t.Fatalf("Player.CacheStats 不正确: %+v err=%v", stats, err)
	}
	if err := p.ClearAudioCache(); err != nil {
		t.Fatalf("清空音频缓存失败: %v", err)
	}
	stats, _ = p.CacheStats()
	if stats.Files != 0 {
		t.Fatalf("清空后应无缓存文件: %+v", stats)
	}

	// 没有缓存时相关方法应安全返回。
	empty := NewPlayer(plainResolver{url: "http://x/a.mp3"}, nil, 0.5)
	if stats, err := empty.CacheStats(); err != nil || stats.Files != 0 {
		t.Fatalf("无缓存时 CacheStats 应返回空: %+v err=%v", stats, err)
	}
	if err := empty.ClearAudioCache(); err != nil {
		t.Fatalf("无缓存时清空不应报错: %v", err)
	}
}
