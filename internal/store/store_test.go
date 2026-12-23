package store

import (
	"path/filepath"
	"strconv"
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

func TestSearchHistoryRoundTrip(t *testing.T) {
	db := newTestStore(t)
	for _, kw := range []string{"周杰伦", "晴天", "  林俊杰  "} {
		if err := db.AddSearchHistory(kw); err != nil {
			t.Fatalf("写入搜索历史失败: %v", err)
		}
	}
	items, err := db.SearchHistory(10)
	if err != nil {
		t.Fatalf("读取搜索历史失败: %v", err)
	}
	want := []string{"林俊杰", "晴天", "周杰伦"}
	if len(items) != len(want) {
		t.Fatalf("搜索历史条数应为 %d，实际 %v", len(want), items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Fatalf("第 %d 条应为 %q，实际 %q", i, want[i], items[i])
		}
	}

	// 重复搜索会把它移到最前，而不是新增一条。
	if err := db.AddSearchHistory("周杰伦"); err != nil {
		t.Fatalf("更新搜索历史失败: %v", err)
	}
	items, _ = db.SearchHistory(10)
	if len(items) != 3 || items[0] != "周杰伦" {
		t.Fatalf("重复关键词应移到最前且不重复: %v", items)
	}

	if err := db.RemoveSearchHistory("晴天"); err != nil {
		t.Fatalf("删除搜索历史失败: %v", err)
	}
	items, _ = db.SearchHistory(10)
	if len(items) != 2 || items[0] != "周杰伦" || items[1] != "林俊杰" {
		t.Fatalf("删除一条后结果不对: %v", items)
	}

	if err := db.ClearSearchHistory(); err != nil {
		t.Fatalf("清空搜索历史失败: %v", err)
	}
	if items, _ := db.SearchHistory(10); len(items) != 0 {
		t.Fatalf("清空后应为空，实际 %v", items)
	}
}

func TestSearchHistoryLimit(t *testing.T) {
	db := newTestStore(t)
	for i := 0; i < searchHistoryLimit+5; i++ {
		if err := db.AddSearchHistory("kw" + strconv.Itoa(i)); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
	}
	items, err := db.SearchHistory(0)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if len(items) > searchHistoryLimit {
		t.Fatalf("最多保留 %d 条，实际 %d 条", searchHistoryLimit, len(items))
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
