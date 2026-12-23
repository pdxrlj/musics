package ui

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// solidImage 生成一张纯色测试图。
func solidImage(w, h int, c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

// TestCoverCacheRoundTrip 校验封面磁盘缓存按 URL 存取。
func TestCoverCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	url := "http://example.com/a.jpg"
	if _, err := readCoverCache(dir, url); err == nil {
		t.Fatal("空缓存目录不应读到内容")
	}
	writeCoverCache(dir, url, []byte("png-bytes"))
	raw, err := readCoverCache(dir, url)
	if err != nil || string(raw) != "png-bytes" {
		t.Fatalf("缓存读写不一致: %q err=%v", raw, err)
	}
	if coverCachePath(dir, url) == coverCachePath(dir, url+"?v=2") {
		t.Fatal("不同 URL 应映射到不同缓存文件")
	}
}

// TestCoverCacheEvictsOldestKeepsRecent 校验封面内存缓存超限时只淘汰最久未用的，
// 而不是整体清空（整体清空会把当前屏幕上的封面一起抹掉，且旧逻辑不让重拉）。
func TestCoverCacheEvictsOldestKeepsRecent(t *testing.T) {
	app := newTestApp(t)
	img := gradientImage(8, 8)
	for i := 0; i < coverImageLimit+2; i++ {
		app.putCoverImage(fmt.Sprintf("k%d", i), img)
	}
	if len(app.coverImages) != coverImageLimit {
		t.Fatalf("缓存应保持在上限 %d，实际 %d", coverImageLimit, len(app.coverImages))
	}
	if app.coverImages["k0"] != nil || app.coverImages["k1"] != nil {
		t.Fatal("最久未用的封面应被逐个淘汰")
	}
	last := fmt.Sprintf("k%d", coverImageLimit+1)
	if app.coverImages[last] == nil {
		t.Fatal("最新写入的封面应保留")
	}

	// 被淘汰的封面应允许重新请求（从磁盘缓存快速恢复）。
	if cmd := app.loadURLCoverCmd("https://example.com/k0.jpg", "k0"); cmd == nil {
		t.Fatal("被淘汰的封面应能重新发起请求")
	}

	// 最近显示过的封面不会被淘汰。
	app2 := newTestApp(t)
	for i := 0; i < coverImageLimit; i++ {
		app2.putCoverImage(fmt.Sprintf("k%d", i), img)
	}
	app2.touchCover("k0")
	app2.putCoverImage("new", img)
	if app2.coverImages["k0"] == nil {
		t.Fatal("刚显示过的封面不应被淘汰")
	}
	if app2.coverImages["k1"] != nil {
		t.Fatal("应淘汰最久未用的 k1")
	}
}

// TestCoverFailureRetriesAfterCooldown 校验封面下载失败后不会永久放弃：
// 冷却期内不重复请求，冷却过后仍在屏幕上的封面会自动重试。
func TestCoverFailureRetriesAfterCooldown(t *testing.T) {
	app := newTestApp(t)
	now := time.Unix(1000, 0)
	app.timeNow = func() time.Time { return now }
	song := sampleSongs()[0]
	song.Cover = "https://example.com/cover.jpg"
	key := song.Key()

	if app.loadCoverCmd(song) == nil {
		t.Fatal("首次应发起封面请求")
	}
	if app.loadCoverCmd(song) != nil {
		t.Fatal("请求进行中不应重复发起")
	}
	// 下载失败返回。
	app.Update(coverMsg{key: key})
	if app.loadCoverCmd(song) != nil {
		t.Fatal("失败冷却期内不应立刻重试")
	}
	now = now.Add(coverRetryGap + time.Second)
	if app.loadCoverCmd(song) == nil {
		t.Fatal("冷却期过后应允许重试")
	}
}

// TestDiscoverVisiblePlaylistCoversRequested 校验推荐页只预取前 8 张歌单封面时，
// 滚动到后面仍可见的歌单封面会由 tick 自动补拉（抖音歌单列表不再有卡片没封面）。
func TestDiscoverVisiblePlaylistCoversRequested(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.srcIdx = 0 // 汽水音乐（抖音）
	app.discover.focus = 1
	app.discover.plCatID = "0"

	pls := make([]model.Playlist, 24)
	for i := range pls {
		pls[i] = model.Playlist{
			ID:     fmt.Sprintf("pl%d", i),
			Name:   fmt.Sprintf("歌单 %d", i),
			Source: "soda",
			Cover:  fmt.Sprintf("https://example.com/pl%d.png", i),
		}
	}
	app.Update(discoverPlaylistsMsg{sourceID: "soda", catID: "0", catName: "每日推荐", playlists: pls})

	// 预取只覆盖前 8 张，后面的还没请求。
	if !app.coverTried[playlistCoverKey(pls[7])] {
		t.Fatal("前 8 张封面应被预取")
	}
	if app.coverTried[playlistCoverKey(pls[12])] {
		t.Fatal("第 13 张封面此时不应被请求")
	}

	// 选中靠后的歌单，让后面的卡片进入可见窗口。
	app.discover.plSel = 12
	app.viewContent()
	app.Update(tickMsg{})

	if !app.coverTried[playlistCoverKey(pls[12])] {
		t.Fatal("滚动到可见的歌单封面应由 tick 自动补拉")
	}
	if app.coverTried[playlistCoverKey(pls[23])] {
		t.Fatal("仍不可见的歌单封面不应提前请求")
	}
}

// TestFitImageLimitsMaxSide 校验抓回的封面按最长边等比缩小，小图原样返回。
func TestFitImageLimitsMaxSide(t *testing.T) {
	big := fitImage(gradientImage(800, 600), 384)
	if b := big.Bounds(); b.Dx() != 384 || b.Dy() != 288 {
		t.Fatalf("800x600 应缩到 384x288，实际 %dx%d", b.Dx(), b.Dy())
	}
	tall := fitImage(gradientImage(300, 900), 384)
	if b := tall.Bounds(); b.Dx() != 128 || b.Dy() != 384 {
		t.Fatalf("300x900 应缩到 128x384，实际 %dx%d", b.Dx(), b.Dy())
	}
	small := gradientImage(100, 80)
	if got := fitImage(small, 384); got.Bounds() != small.Bounds() {
		t.Fatalf("小图不应放大，实际 %v", got.Bounds())
	}
}
