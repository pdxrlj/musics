package catalog

import (
	"context"
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

// fakeDiscoverSource 构造一个不访问网络的推荐歌单来源。
func fakeDiscoverSource(id string, toplists []model.TopList) *Source {
	return &Source{
		ID: id, Name: id, Badge: id,
		TopListsFn: func() ([]model.TopList, error) { return toplists, nil },
		PlaylistCategoriesFn: func() ([]model.PlaylistCategory, error) {
			return []model.PlaylistCategory{{ID: "c1", Name: "每日推荐", Group: "推荐"}}, nil
		},
		CategoryPlaylistsFn: func(categoryID string, page, limit int) ([]model.Playlist, error) {
			return []model.Playlist{{ID: "pl-" + categoryID, Name: "歌单" + categoryID, TrackCount: 10}}, nil
		},
		PlaylistSongsFn: func(playlistID string) ([]model.Song, error) {
			return []model.Song{{ID: "s1", Name: "晴天", Artist: "周杰伦"}}, nil
		},
	}
}

func TestHasDiscover(t *testing.T) {
	with := fakeDiscoverSource("x", nil)
	if !with.HasDiscover() {
		t.Fatal("三类函数齐全时应支持推荐歌单")
	}
	if (&Source{ID: "y"}).HasDiscover() {
		t.Fatal("缺少推荐接口时不应报告支持")
	}
}

func TestDiscoverCategoriesAddsSodaEntries(t *testing.T) {
	src := fakeDiscoverSource("soda", nil)
	cat := NewWithSources([]*Source{src})

	cats, err := cat.DiscoverCategories(context.Background(), "soda")
	if err != nil {
		t.Fatalf("获取汽水推荐分类失败: %v", err)
	}
	if len(cats) != 3 {
		t.Fatalf("汽水应有两个内置入口 + 一个真实分类，实际 %d 个", len(cats))
	}
	if cats[0].ID != SodaChartsCategory || cats[0].Name != "抖音热歌榜" {
		t.Fatalf("第一个分类应是抖音热歌榜，实际 %+v", cats[0])
	}
	if cats[1].ID != SodaMixCategory {
		t.Fatalf("第二个分类应是汽水推荐歌单，实际 %+v", cats[1])
	}
	if cats[2].ID != "c1" {
		t.Fatalf("真实分类应排在后面，实际 %+v", cats[2])
	}
}

func TestCategoryPlaylistsSplitsSodaTopLists(t *testing.T) {
	src := fakeDiscoverSource("soda", []model.TopList{
		{ID: "chart1", Name: "热歌榜", TrackCount: 50, Extra: map[string]string{"toplist_type": "chart"}},
		{ID: "chart2", Name: "新歌榜", TrackCount: 50, Extra: map[string]string{"toplist_type": "chart"}},
		{ID: "mix1", Name: "通勤歌单", TrackCount: 30, Extra: map[string]string{"toplist_type": "playlist"}},
	})
	cat := NewWithSources([]*Source{src})

	charts, err := cat.CategoryPlaylists(context.Background(), "soda", SodaChartsCategory, 10)
	if err != nil {
		t.Fatalf("获取官方榜失败: %v", err)
	}
	if len(charts) != 2 || charts[0].ID != "chart1" || charts[0].Source != "soda" {
		t.Fatalf("抖音热歌榜应只包含官方榜单: %+v", charts)
	}

	mix, err := cat.CategoryPlaylists(context.Background(), "soda", SodaMixCategory, 10)
	if err != nil {
		t.Fatalf("获取推荐歌单失败: %v", err)
	}
	if len(mix) != 1 || mix[0].ID != "mix1" {
		t.Fatalf("推荐歌单应只包含 playlist 类型: %+v", mix)
	}

	plain, err := cat.CategoryPlaylists(context.Background(), "soda", "c1", 10)
	if err != nil {
		t.Fatalf("普通分类失败: %v", err)
	}
	if len(plain) != 1 || plain[0].ID != "pl-c1" {
		t.Fatalf("普通分类应走 CategoryPlaylistsFn: %+v", plain)
	}
}

func TestPlaylistSongsWrapsSource(t *testing.T) {
	cat := NewWithSources([]*Source{fakeDiscoverSource("soda", nil)})
	songs, err := cat.PlaylistSongs(context.Background(), "soda", "pl-1", 5)
	if err != nil {
		t.Fatalf("获取歌单歌曲失败: %v", err)
	}
	if len(songs) != 1 || songs[0].Title() != "晴天" || songs[0].SourceID != "soda" || songs[0].Badge() != "soda" {
		t.Fatalf("歌曲应补齐来源信息: %+v", songs)
	}
}
