package media

import (
	"context"
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"music_demo/internal/catalog"
)

// writeTestWAV 生成一段 440Hz 的正弦波 WAV，用于验证解码与 seek。
func writeTestWAV(t *testing.T, seconds int) string {
	t.Helper()

	const sampleRate = 44100
	samples := sampleRate * seconds
	dataSize := samples * 2 // 单声道 16bit

	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // 单声道
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], sampleRate*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))

	for i := 0; i < samples; i++ {
		value := int16(math.Sin(2*math.Pi*440*float64(i)/sampleRate) * 12000)
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(value))
	}

	path := filepath.Join(t.TempDir(), "tone.wav")
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatalf("写入测试音频失败: %v", err)
	}
	return path
}

func TestDecodeWavAndSeek(t *testing.T) {
	path := writeTestWAV(t, 1)

	streamer, format, err := decode(path, "wav")
	if err != nil {
		t.Fatalf("解码 WAV 失败: %v", err)
	}
	defer streamer.Close()

	if format.SampleRate != 44100 {
		t.Fatalf("采样率应为 44100，实际 %v", format.SampleRate)
	}
	if streamer.Len() != 44100 {
		t.Fatalf("总样本数应为 44100，实际 %d", streamer.Len())
	}

	if err := streamer.Seek(22050); err != nil {
		t.Fatalf("seek 失败: %v", err)
	}
	if pos := streamer.Position(); pos != 22050 {
		t.Fatalf("seek 后位置应为 22050，实际 %d", pos)
	}
}

func TestNormalizeExt(t *testing.T) {
	cases := map[string]string{
		"mp3":  "mp3",
		"FLAC": "flac",
		".ogg": "ogg",
	}
	for in, want := range cases {
		if got := normalizeExt(in, "http://x/y"); got != want {
			t.Fatalf("normalizeExt(%q) = %q，期望 %q", in, got, want)
		}
	}
	if got := normalizeExt("", "https://x/a/b/song.flac?token=1"); got != "flac" {
		t.Fatalf("应从 URL 推断扩展名，实际 %q", got)
	}
	if got := normalizeExt("", "https://x/stream"); got != "mp3" {
		t.Fatalf("无法推断时应回落 mp3，实际 %q", got)
	}
}

func TestCacheFetchReusesDownload(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte("fake-audio-bytes"))
	}))
	defer server.Close()

	cache, err := NewCache(t.TempDir(), 5)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}

	url := server.URL + "/song.mp3"
	first, err := cache.Fetch(context.Background(), url, "mp3")
	if err != nil {
		t.Fatalf("首次下载失败: %v", err)
	}
	second, err := cache.Fetch(context.Background(), url, "mp3")
	if err != nil {
		t.Fatalf("二次下载失败: %v", err)
	}
	if first != second {
		t.Fatalf("同一地址应复用缓存: %s vs %s", first, second)
	}
	if hits != 1 {
		t.Fatalf("第二次应命中缓存，实际请求 %d 次", hits)
	}
	info, err := os.Stat(first)
	if err != nil || info.Size() == 0 {
		t.Fatalf("缓存文件异常: %v", err)
	}
}

func TestCacheFetchReportsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	cache, _ := NewCache(t.TempDir(), 3)
	if _, err := cache.Fetch(context.Background(), server.URL+"/x.mp3", "mp3"); err == nil {
		t.Fatal("HTTP 403 应返回错误")
	}
}

// TestAudioHeadersAddsBilibiliReferer 回归：B 站音频 CDN 不带 Referer 会返回 403。
func TestAudioHeadersAddsBilibiliReferer(t *testing.T) {
	if ref := audioHeaders("https://upos-sz-estghw.bilivideo.com/upgcxcode/x.m4s?e=1")["Referer"]; ref != "https://www.bilibili.com/" {
		t.Fatalf("B 站 CDN 下载需要 Referer，实际 %q", ref)
	}
	if _, ok := audioHeaders("https://ws.stream.qqmusic.qq.com/x.mp3")["Referer"]; ok {
		t.Fatal("其它来源不应附加 B 站 Referer")
	}
	if ua := audioHeaders("https://x/a.mp3")["User-Agent"]; ua == "" {
		t.Fatal("应始终带 User-Agent")
	}
}

// TestPrepareAudioSniffsRealFormat 校验声明格式与文件内容不一致时按真实格式解码。
func TestPrepareAudioSniffsRealFormat(t *testing.T) {
	dir := t.TempDir()

	// 咪咕会把 mp3 字节流标成 flac。
	mp3AsFlac := filepath.Join(dir, "fake.flac")
	if err := os.WriteFile(mp3AsFlac, []byte{0xFF, 0xFB, 0xE0, 0x64, 0x00, 0x00}, 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	file, err := prepareAudio(context.Background(), mp3AsFlac, "flac")
	if err != nil {
		t.Fatalf("prepareAudio 不应报错: %v", err)
	}
	if file.kind != "mp3" {
		t.Fatalf("应按文件头识别为 mp3，实际 %q", file.kind)
	}

	// 反向：扩展名是 mp3，实际是 flac。
	flacAsMp3 := filepath.Join(dir, "real.mp3")
	if err := os.WriteFile(flacAsMp3, []byte("fLaC\x00\x00\x00\x22"), 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	file, err = prepareAudio(context.Background(), flacAsMp3, "mp3")
	if err != nil {
		t.Fatalf("prepareAudio 不应报错: %v", err)
	}
	if file.kind != "flac" {
		t.Fatalf("应按文件头识别为 flac，实际 %q", file.kind)
	}
}

func TestCacheSweepKeepsLimit(t *testing.T) {
	dir := t.TempDir()
	cache, err := NewCache(dir, 2)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	for _, name := range []string{"a.mp3", "b.mp3", "c.mp3", "d.mp3"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("准备缓存文件失败: %v", err)
		}
	}
	cache.sweep()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取缓存目录失败: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("清理后应保留 2 个文件，实际 %d", len(entries))
	}
}

// swapResolver 同时实现 Resolver 与 StreamResolver，用于验证换源信息的传递。
type swapResolver struct {
	info catalog.ResolveInfo
	err  error
}

func (r swapResolver) StreamURL(context.Context, catalog.Song) (string, error) {
	return r.info.URL, r.err
}

func (r swapResolver) ResolveStream(context.Context, catalog.Song) (catalog.ResolveInfo, error) {
	return r.info, r.err
}

// plainResolver 只实现 StreamURL，模拟不支持换源信息的老解析器。
type plainResolver struct{ url string }

func (r plainResolver) StreamURL(context.Context, catalog.Song) (string, error) { return r.url, nil }

func TestPlayerResolveCarriesSwapInfo(t *testing.T) {
	info := catalog.ResolveInfo{URL: "https://x/a.flac", Ext: "flac", AltTitle: "晴天", AltSource: "咪咕音乐", Reason: "paid"}
	p := NewPlayer(swapResolver{info: info}, nil, 0.5)

	url, ext, note, swapped, err := p.resolve(context.Background(), catalog.Song{})
	if err != nil {
		t.Fatalf("解析不应报错: %v", err)
	}
	if url != info.URL || ext != "flac" || !swapped {
		t.Fatalf("应带出回退地址与真实格式，实际 url=%q ext=%q swapped=%v", url, ext, swapped)
	}
	if !strings.Contains(note, "咪咕音乐") {
		t.Fatalf("应带出换源提示，实际 %q", note)
	}
}

func TestPlayerResolveWithoutSwap(t *testing.T) {
	p := NewPlayer(plainResolver{url: "https://x/b.mp3"}, nil, 0.5)

	url, ext, note, swapped, err := p.resolve(context.Background(), catalog.Song{})
	if err != nil || url != "https://x/b.mp3" {
		t.Fatalf("解析器不支持换源时也要能播放，实际 url=%q err=%v", url, err)
	}
	if swapped || note != "" || ext != "" {
		t.Fatalf("未换源时不应携带额外信息，实际 ext=%q note=%q", ext, note)
	}
}

// shortStreamer 模拟 mp3 解码器：最后一帧只返回不足请求长度的采样且 ok 仍为 true。
type shortStreamer struct {
	left int
}

func (s *shortStreamer) Stream(samples [][2]float64) (int, bool) {
	if s.left <= 0 {
		return 0, false
	}
	n := len(samples)
	if n > s.left {
		n = s.left
	}
	s.left -= n
	return n, true
}

func (s *shortStreamer) Err() error { return nil }

// TestEndWatcherShortReadEnds 回归：mp3 解码器收尾时返回「短读 + ok=true」，
// beep.Mixer 会据此直接摘流、不再回调 ok=false，endWatcher 必须把短读也当成播放结束，
// 否则歌曲播完状态永远停在「播放中」，界面不会自动切下一首。
func TestEndWatcherShortReadEnds(t *testing.T) {
	ended := 0
	w := &endWatcher{
		Streamer: &shortStreamer{left: 512 + 100},
		onEnd:    func() { ended++ },
	}
	buf := make([][2]float64, 512)

	if n, ok := w.Stream(buf); n != 512 || !ok {
		t.Fatalf("首次应读满 512，实际 n=%d ok=%v", n, ok)
	}
	if ended != 0 {
		t.Fatal("未到结尾不应触发结束回调")
	}
	// 最后一帧：短读 100 个采样，ok 仍为 true。
	if n, ok := w.Stream(buf); n != 100 || !ok {
		t.Fatalf("末帧应短读 100，实际 n=%d ok=%v", n, ok)
	}
	if ended != 1 {
		t.Fatalf("短读应立即触发结束回调一次，实际 %d 次", ended)
	}
	// 之后再被调用也不应重复触发。
	_, _ = w.Stream(buf)
	if ended != 1 {
		t.Fatalf("结束回调只应触发一次，实际 %d 次", ended)
	}
}
