package media

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
)

// ringSong 造一首带独立键的测试歌曲。
func ringSong(id string) catalog.Song {
	return catalog.Song{
		SourceID: "kugou", SourceName: "酷狗音乐", SourceBadge: "酷狗",
		Song: model.Song{ID: id, Name: "歌曲 " + id, Artist: "测试歌手", Duration: 200, Ext: "mp3"},
	}
}

// countResolver 记录解析次数，可按次数生成不同地址或让首次失败。
type countResolver struct {
	mu        sync.Mutex
	calls     int
	base      string
	failFirst bool
}

func (r *countResolver) StreamURL(context.Context, catalog.Song) (string, error) {
	r.mu.Lock()
	r.calls++
	n := r.calls
	r.mu.Unlock()
	if r.failFirst && n == 1 {
		return "", fmt.Errorf("模拟解析失败")
	}
	// 每次解析都换一个带签名的地址，模拟真实平台地址会变的情况。
	return fmt.Sprintf("%s/song.mp3?sign=%d", r.base, n), nil
}

func (r *countResolver) Calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

// audioServer 返回一个统计命中次数的测试音频服务。
func audioServer(t *testing.T) (*httptest.Server, func() int) {
	t.Helper()
	var mu sync.Mutex
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		_, _ = w.Write([]byte("fake-audio-bytes"))
	}))
	t.Cleanup(server.Close)
	return server, func() int {
		mu.Lock()
		defer mu.Unlock()
		return hits
	}
}

// TestFetchKeyedReusesAcrossURLChange 校验同一歌曲键换了地址仍命中同一份缓存。
func TestFetchKeyedReusesAcrossURLChange(t *testing.T) {
	server, hits := audioServer(t)
	cache, err := NewCache(t.TempDir(), 10)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}

	first, err := cache.FetchKeyed(context.Background(), "kugou|1", server.URL+"/a.mp3?sign=1", "mp3", nil)
	if err != nil {
		t.Fatalf("首次下载失败: %v", err)
	}
	second, err := cache.FetchKeyed(context.Background(), "kugou|1", server.URL+"/b.mp3?sign=2", "mp3", nil)
	if err != nil {
		t.Fatalf("二次下载失败: %v", err)
	}
	if first != second {
		t.Fatalf("同一歌曲键应复用同一缓存文件: %s vs %s", first, second)
	}
	if hits() != 1 {
		t.Fatalf("地址变化也应命中缓存，实际请求 %d 次", hits())
	}
}

// TestRingCacheEvictsOldest 校验环形缓存只保留最近 N 首，超出的旧歌连同文件一起淘汰。
func TestRingCacheEvictsOldest(t *testing.T) {
	server, hits := audioServer(t)
	cache, err := NewCache(t.TempDir(), 20)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	p := NewPlayer(&countResolver{base: server.URL}, cache, 0.5)
	p.ringSize = 3

	var paths []string
	for i := 0; i < 4; i++ {
		e, err := p.obtain(context.Background(), ringSong(fmt.Sprintf("s%d", i)), nil)
		if err != nil {
			t.Fatalf("第 %d 首获取失败: %v", i, err)
		}
		paths = append(paths, e.path)
	}
	if hits() != 4 {
		t.Fatalf("4 首各下载一次，实际请求 %d 次", hits())
	}
	if len(p.ringOrder) != 3 || len(p.ring) != 3 {
		t.Fatalf("环形缓存应只保留 3 首，实际 order=%d ring=%d", len(p.ringOrder), len(p.ring))
	}
	if _, ok := p.ringGet(ringSong("s0").Key()); ok {
		t.Fatal("最旧的 s0 应已被淘汰")
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatalf("被淘汰歌曲的缓存文件应删除，stat err=%v", err)
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		if _, ok := p.ringGet(ringSong(id).Key()); !ok {
			t.Fatalf("%s 应仍在环形缓存里", id)
		}
		if _, err := os.Stat(paths[int(id[1]-'0')]); err != nil {
			t.Fatalf("%s 的缓存文件不应被删: %v", id, err)
		}
	}
}

// TestRingCacheSkipsResolveAndDownload 校验已缓存的歌再次获取时不再解析地址、不再下载。
func TestRingCacheSkipsResolveAndDownload(t *testing.T) {
	server, hits := audioServer(t)
	cache, err := NewCache(t.TempDir(), 20)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	res := &countResolver{base: server.URL}
	p := NewPlayer(res, cache, 0.5)
	song := ringSong("again")

	first, err := p.obtain(context.Background(), song, nil)
	if err != nil {
		t.Fatalf("首次获取失败: %v", err)
	}
	second, err := p.obtain(context.Background(), song, nil)
	if err != nil {
		t.Fatalf("二次获取失败: %v", err)
	}
	if first.path != second.path {
		t.Fatalf("应返回同一缓存文件: %s vs %s", first.path, second.path)
	}
	if res.Calls() != 1 {
		t.Fatalf("命中缓存不应再解析地址，实际解析 %d 次", res.Calls())
	}
	if hits() != 1 {
		t.Fatalf("命中缓存不应再下载，实际请求 %d 次", hits())
	}
}

// waitRing 等待环形缓存里出现指定歌曲（预取是异步的）。
func waitRing(t *testing.T, p *Player, key string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := p.ringGet(key); ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待预取 %s 超时", key)
}

// waitNoInflight 等待指定歌曲的在途请求结束。
func waitNoInflight(t *testing.T, p *Player, key string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p.ringMu.Lock()
		_, busy := p.ringInflight[key]
		p.ringMu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待 %s 在途请求结束超时", key)
}

// TestPrefetchThenPlayReusesDownload 校验预取过的下一首在真正播放时直接复用，不重复请求。
func TestPrefetchThenPlayReusesDownload(t *testing.T) {
	server, hits := audioServer(t)
	cache, err := NewCache(t.TempDir(), 20)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	res := &countResolver{base: server.URL}
	p := NewPlayer(res, cache, 0.5)
	next := ringSong("next")

	p.Prefetch(context.Background(), next)
	waitRing(t, p, next.Key())
	if hits() != 1 {
		t.Fatalf("预取应下载一次，实际请求 %d 次", hits())
	}

	if _, err := p.obtain(context.Background(), next, nil); err != nil {
		t.Fatalf("播放预取过的歌失败: %v", err)
	}
	if res.Calls() != 1 || hits() != 1 {
		t.Fatalf("预取过的歌播放时不应再解析/下载，实际解析 %d 次、下载 %d 次", res.Calls(), hits())
	}
}

// TestPrefetchFailureRetriedOnPlay 校验预取失败不会缓存错误，真正播放时重新拉取并成功。
func TestPrefetchFailureRetriedOnPlay(t *testing.T) {
	server, hits := audioServer(t)
	cache, err := NewCache(t.TempDir(), 20)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	res := &countResolver{base: server.URL, failFirst: true}
	p := NewPlayer(res, cache, 0.5)
	song := ringSong("retry")

	p.Prefetch(context.Background(), song)
	waitNoInflight(t, p, song.Key())
	if _, ok := p.ringGet(song.Key()); ok {
		t.Fatal("预取失败不应写入环形缓存")
	}

	if _, err := p.obtain(context.Background(), song, nil); err != nil {
		t.Fatalf("预取失败后播放应重新拉取成功: %v", err)
	}
	if res.Calls() != 2 || hits() != 1 {
		t.Fatalf("应解析 2 次、下载 1 次，实际解析 %d 次、下载 %d 次", res.Calls(), hits())
	}
}
