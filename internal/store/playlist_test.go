package store

import (
	"testing"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

func TestPlaylistFavoritesToggleOrderAndPersistence(t *testing.T) {
	db := newTestStore(t)
	first := model.Playlist{
		ID: "1", Name: "每日推荐", Source: "netease", Creator: "网易云音乐",
		TrackCount: 20, Description: "每日推荐歌单", Cover: "https://example.com/a.jpg",
		Extra: map[string]string{"k": "v"},
	}
	second := model.Playlist{ID: "1", Name: "酷狗热歌", Source: "kugou", TrackCount: 50}

	if on, err := db.TogglePlaylistFavorite(first); err != nil || !on {
		t.Fatalf("首次收藏应成功: on=%v err=%v", on, err)
	}
	time.Sleep(2 * time.Millisecond)
	if on, err := db.TogglePlaylistFavorite(second); err != nil || !on {
		t.Fatalf("第二个平台同 ID 的歌单应可独立收藏: on=%v err=%v", on, err)
	}

	list, err := db.PlaylistFavorites()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("应有 2 个收藏歌单，实际 %d", len(list))
	}
	// 后收藏的在前（置顶顺序）。
	if list[0].Source != "kugou" || list[1].Source != "netease" {
		t.Fatalf("收藏顺序不正确: %+v", list)
	}
	if list[1].Name != "每日推荐" || list[1].Creator != "网易云音乐" || list[1].TrackCount != 20 ||
		list[1].Description != "每日推荐歌单" || list[1].Cover != "https://example.com/a.jpg" ||
		list[1].Extra["k"] != "v" {
		t.Fatalf("歌单字段未完整持久化: %+v", list[1])
	}

	// 再按一次取消收藏。
	if on, err := db.TogglePlaylistFavorite(first); err != nil || on {
		t.Fatalf("再次收藏应取消: on=%v err=%v", on, err)
	}
	list, _ = db.PlaylistFavorites()
	if len(list) != 1 || list[0].Source != "kugou" {
		t.Fatalf("取消收藏后应只剩 1 个，实际 %+v", list)
	}
}
