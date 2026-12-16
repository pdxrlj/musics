package ui

import (
	"fmt"
	"testing"

	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// followSongs 生成一组键各不相同的测试歌曲，方便区分不同歌单。
func followSongs(prefix string, n int) []catalog.Song {
	out := make([]catalog.Song, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, catalog.Song{
			SourceID: "kugou", SourceName: "酷狗音乐", SourceBadge: "酷狗",
			Song: model.Song{
				ID:       fmt.Sprintf("%s-%d", prefix, i),
				Name:     fmt.Sprintf("%s 歌曲 %d", prefix, i),
				Artist:   "测试歌手",
				Duration: 200,
				Ext:      "mp3",
			},
		})
	}
	return out
}

// TestQueueIndexOf 校验 Queue.IndexOf 命中返回下标、未命中返回 -1。
func TestQueueIndexOf(t *testing.T) {
	var q catalog.Queue
	songs := followSongs("a", 3)
	q.Set(songs, 1)
	if got := q.IndexOf(songs[2].Key()); got != 2 {
		t.Fatalf("IndexOf 命中应为 2，实际 %d", got)
	}
	if got := q.IndexOf("不存在的歌"); got != -1 {
		t.Fatalf("IndexOf 未命中应为 -1，实际 %d", got)
	}
}

// TestAdoptQueueFollowsPlayedSong 校验进入歌单时正在播放的歌若在列表里，
// 队列下标停在它上面，播完接着播列表里的下一首。
func TestAdoptQueueFollowsPlayedSong(t *testing.T) {
	app := newTestApp(t)
	list := followSongs("pl", 4)
	app.discover.songs.Set(list)
	app.discover.songs.cursor = 0
	playing := list[2]
	app.status = media.Status{State: media.StatePlaying, Song: &playing}

	app.adoptQueue(&app.discover.songs)
	if app.queue.Len() != 4 || app.queue.Index() != 2 {
		t.Fatalf("队列应指向正在播放的第 3 首（下标 2），实际长度 %d 下标 %d", app.queue.Len(), app.queue.Index())
	}
	cur, ok := app.queue.Current()
	if !ok || cur.Key() != playing.Key() {
		t.Fatalf("队列当前应为正在播放的歌，实际 %q", cur.Title())
	}
	next, ok := app.advanceAfterFinish(playing)
	if !ok || next.Key() != list[3].Key() {
		t.Fatalf("播完应接歌单第 4 首，实际 %q", next.Title())
	}
}

// TestEnterPlaylistContinuesAfterFinish 校验播放途中进入另一个歌单：
// 当前歌播完后先播该歌单当前指向的歌，之后按歌单顺序继续并循环。
func TestEnterPlaylistContinuesAfterFinish(t *testing.T) {
	app := newTestApp(t)
	old := followSongs("old", 3)
	app.queue.Set(old, 0)
	app.status = media.Status{State: media.StatePlaying, Song: &old[0]}

	pl := followSongs("new", 3)
	app.tab = TabDiscover
	app.discover.focus = 1
	app.discover.playlists = []model.Playlist{{ID: "pl1", Name: "新歌单", Source: "kugou"}}
	app.discover.plSel = 0
	app.discover.songs.Set(pl)
	app.discover.songsFor = "pl1"

	if cmd := app.discoverEnter(); cmd != nil {
		t.Fatal("歌曲已加载时进入歌单不应再发请求")
	}
	if app.discover.focus != 2 {
		t.Fatalf("回车后应聚焦歌曲栏，实际 %d", app.discover.focus)
	}
	if app.queue.Len() != len(pl) {
		t.Fatalf("进入歌单后队列应换成该歌单（%d 首），实际 %d 首", len(pl), app.queue.Len())
	}

	// 正在播的旧歌不在新歌单里：播完先播新歌单当前指向的第一首。
	first, ok := app.advanceAfterFinish(old[0])
	if !ok || first.Key() != pl[0].Key() {
		t.Fatalf("播完应接着播新歌单第一首，实际 %q", first.Title())
	}
	// 之后依次播完歌单里的每一首，最后循环回第一首。
	app.status.Song = &first
	second, ok := app.advanceAfterFinish(first)
	if !ok || second.Key() != pl[1].Key() {
		t.Fatalf("应接歌单第 2 首，实际 %q", second.Title())
	}
	app.status.Song = &second
	third, ok := app.advanceAfterFinish(second)
	if !ok || third.Key() != pl[2].Key() {
		t.Fatalf("应接歌单第 3 首，实际 %q", third.Title())
	}
	app.status.Song = &third
	looped, ok := app.advanceAfterFinish(third)
	if !ok || looped.Key() != pl[0].Key() {
		t.Fatalf("播到末尾应循环回歌单第 1 首，实际 %q", looped.Title())
	}
}

// TestDiscoverSongsLoadedAdoptsQueue 校验进入歌单后歌曲异步到达时自动设为播放队列。
func TestDiscoverSongsLoadedAdoptsQueue(t *testing.T) {
	app := newTestApp(t)
	app.discoverSources = []*catalog.Source{{ID: "kugou", Name: "酷狗音乐", Badge: "酷狗"}}
	app.discover.srcIdx = 0
	app.tab = TabDiscover
	app.discover.focus = 2
	app.discover.songsFor = "pl1"
	app.discover.songsLoading = true

	pl := followSongs("pl", 3)
	old := followSongs("old", 1)[0]
	app.status = media.Status{State: media.StatePlaying, Song: &old}

	if _, cmd := app.onDiscoverSongs(discoverSongsMsg{
		sourceID: "kugou", playlistID: "pl1", playlistName: "新歌单", songs: pl,
	}); cmd != nil {
		t.Fatal("歌曲到达后不应再发命令")
	}
	if app.queue.Len() != len(pl) {
		t.Fatalf("歌曲到达后队列应为该歌单（%d 首），实际 %d 首", len(pl), app.queue.Len())
	}
	next, ok := app.advanceAfterFinish(old)
	if !ok || next.Key() != pl[0].Key() {
		t.Fatalf("旧歌播完应接着播新歌单第一首，实际 %q", next.Title())
	}
}

// TestRankEnterAdoptsQueue 校验进入榜单歌曲栏时把该榜单设为播放队列。
func TestRankEnterAdoptsQueue(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabRank
	app.rank.focus = 0
	list := followSongs("rk", 3)
	app.rank.songs.Set(list)
	app.rank.songs.MoveTo(1, 10)
	playing := followSongs("other", 1)[0]
	app.status = media.Status{State: media.StatePlaying, Song: &playing}

	if cmd := app.enterPressed(); cmd != nil {
		t.Fatal("榜单歌曲已加载时进入不应再发请求")
	}
	if app.rank.focus != 1 {
		t.Fatalf("回车后应聚焦榜单歌曲栏，实际 %d", app.rank.focus)
	}
	if app.queue.Len() != len(list) || app.queue.Index() != 1 {
		t.Fatalf("队列应为该榜单并停在当前高亮的第 2 首，实际长度 %d 下标 %d", app.queue.Len(), app.queue.Index())
	}
	next, ok := app.advanceAfterFinish(playing)
	if !ok || next.Key() != list[1].Key() {
		t.Fatalf("旧歌播完应播榜单高亮的那首，实际 %q", next.Title())
	}
}

// TestQueueNextWhenDetached 校验队列刚切到新歌单而旧歌还在播时，「下一首」指向新列表当前那首。
func TestQueueNextWhenDetached(t *testing.T) {
	app := newTestApp(t)
	pl := followSongs("pl", 3)
	app.discover.songs.Set(pl)
	app.adoptQueue(&app.discover.songs)

	old := followSongs("old", 1)[0]
	app.status = media.Status{State: media.StatePlaying, Song: &old}
	next, ok := app.queueNext()
	if !ok || next.Key() != pl[0].Key() {
		t.Fatalf("下一首应为新歌单当前指向的第一首，实际 %q", next.Title())
	}
}

// TestQueueFocusAlignsQueueWithPlayedSong 校验 startPlay 前让队列对齐正在播放的歌。
func TestQueueFocusAlignsQueueWithPlayedSong(t *testing.T) {
	app := newTestApp(t)
	songs := followSongs("s", 3)
	app.tab = TabSearch
	app.search.list.Set(songs)
	app.queue.Set(songs, 0)

	// 队列里已有这首歌：下标跳过去。
	app.queueFocus(songs[2])
	if app.queue.Index() != 2 {
		t.Fatalf("队列下标应跳到 2，实际 %d", app.queue.Index())
	}

	// 队列里没有但当前列表有：按当前列表重建队列并停在这首。
	app.queue.Set(followSongs("x", 2), 0)
	app.queueFocus(songs[1])
	if app.queue.Len() != 3 || app.queue.Index() != 1 {
		t.Fatalf("应按当前列表重建队列并停在下标 1，实际长度 %d 下标 %d", app.queue.Len(), app.queue.Index())
	}

	// 哪里都找不到：单曲成队，播完即结束。
	orphan := followSongs("z", 1)[0]
	app.queueFocus(orphan)
	if app.queue.Len() != 1 || app.queue.Index() != 0 {
		t.Fatalf("应单曲成队，实际长度 %d 下标 %d", app.queue.Len(), app.queue.Index())
	}
	if _, ok := app.advanceAfterFinish(orphan); ok {
		t.Fatal("单曲队列播完应结束播放")
	}
}

// TestPrefetchNextSong 校验播放中把队列下一首交给播放器预取，单曲或出错时不预取。
func TestPrefetchNextSong(t *testing.T) {
	app := newTestApp(t)
	fake := &fakePlayer{}
	app.player = fake
	songs := followSongs("pf", 3)
	app.queue.Set(songs, 0)
	st := media.Status{State: media.StatePlaying, Song: &songs[0]}

	app.prefetchNext(st)
	if len(fake.prefetched) != 1 || fake.prefetched[0] != songs[1].Key() {
		t.Fatalf("应预取队列下一首 %q，实际 %v", songs[1].Key(), fake.prefetched)
	}

	fake.prefetched = nil
	app.queue.Set(songs[:1], 0)
	app.prefetchNext(st)
	if len(fake.prefetched) != 0 {
		t.Fatalf("单曲队列不应预取，实际 %v", fake.prefetched)
	}

	app.queue.Set(songs, 0)
	app.prefetchNext(media.Status{State: media.StateError, Song: &songs[0]})
	if len(fake.prefetched) != 0 {
		t.Fatalf("出错状态不应预取，实际 %v", fake.prefetched)
	}
}

// TestTickAutoAdvancesOnFinish 校验播放器报「已播完」的 tick 会自动播放队列下一首，
// 且返回的命令非空（里面带着续上的 tick，否则下一首播完就不会再自动切歌）。
func TestTickAutoAdvancesOnFinish(t *testing.T) {
	app := newTestApp(t)
	fake := &fakePlayer{}
	app.player = fake
	songs := followSongs("tick", 3)
	app.queue.Set(songs, 0)
	fake.status = media.Status{State: media.StateFinished, Song: &songs[0]}

	_, cmd := app.Update(tickMsg{})
	if cmd == nil {
		t.Fatal("tick 应返回命令")
	}
	if len(fake.played) != 1 || fake.played[0] != songs[1].Key() {
		t.Fatalf("应自动播放下一首 %q，实际 %v", songs[1].Key(), fake.played)
	}
}
