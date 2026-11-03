package store

import (
	"path/filepath"
	"testing"

	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func testSong(id, name string) catalog.Song {
	return catalog.Song{
		SourceID:   "kugou",
		SourceName: "酷狗音乐",
		Song: model.Song{
			ID:       id,
			Name:     name,
			Artist:   "周杰伦",
			Duration: 269,
			Ext:      "mp3",
			Extra:    map[string]string{"hash": "x"},
		},
	}
}

func TestHistoryDedupesAndCounts(t *testing.T) {
	db := newTestStore(t)
	song := testSong("h1", "晴天")

	if err := db.AddHistory(song); err != nil {
		t.Fatalf("写入历史失败: %v", err)
	}
	if err := db.AddHistory(song); err != nil {
		t.Fatalf("写入历史失败: %v", err)
	}

	records, err := db.History(10)
	if err != nil {
		t.Fatalf("读取历史失败: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("同一首歌应只有一条历史，实际 %d 条", len(records))
	}
	if records[0].PlayCount != 2 {
		t.Fatalf("播放次数应为 2，实际 %d", records[0].PlayCount)
	}
	if records[0].Song.Title() != "晴天" || records[0].Song.SourceName != "酷狗音乐" {
		t.Fatalf("反序列化后字段丢失: %+v", records[0].Song)
	}
	if records[0].Song.Extra["hash"] != "x" {
		t.Fatal("Extra 字段未持久化")
	}
}

func TestHistoryRemoveAndClear(t *testing.T) {
	db := newTestStore(t)
	first := testSong("h1", "晴天")
	second := testSong("h2", "稻香")

	_ = db.AddHistory(first)
	_ = db.AddHistory(second)

	if err := db.RemoveHistory(first.Key()); err != nil {
		t.Fatalf("删除历史失败: %v", err)
	}
	records, _ := db.History(10)
	if len(records) != 1 || records[0].Song.Title() != "稻香" {
		t.Fatalf("删除结果不正确: %+v", records)
	}

	if err := db.ClearHistory(); err != nil {
		t.Fatalf("清空历史失败: %v", err)
	}
	if records, _ := db.History(10); len(records) != 0 {
		t.Fatalf("清空后应为空，实际 %d 条", len(records))
	}
}

func TestToggleFavorite(t *testing.T) {
	db := newTestStore(t)
	song := testSong("f1", "七里香")

	added, err := db.ToggleFavorite(song)
	if err != nil || !added {
		t.Fatalf("首次收藏应成功，added=%v err=%v", added, err)
	}

	keys, err := db.FavoriteKeys()
	if err != nil || !keys[song.Key()] {
		t.Fatalf("收藏键集合缺少歌曲: %v", keys)
	}

	added, err = db.ToggleFavorite(song)
	if err != nil || added {
		t.Fatalf("再次调用应取消收藏，added=%v err=%v", added, err)
	}

	favorites, _ := db.Favorites()
	if len(favorites) != 0 {
		t.Fatalf("取消后收藏应为空，实际 %d 条", len(favorites))
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	db := newTestStore(t)
	if err := db.SetSetting("volume", "0.42"); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	if got := db.Setting("volume"); got != "0.42" {
		t.Fatalf("配置读取错误: %s", got)
	}
	if got := db.Setting("missing"); got != "" {
		t.Fatalf("不存在的配置应返回空字符串，实际 %q", got)
	}
}
