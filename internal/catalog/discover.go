package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// 汽水音乐的两个虚拟推荐分类。
// 汽水客户端里的「抖音热歌」对应的就是汽水官方热歌榜，接口侧通过 GetTopLists
// 拿到官方榜与发现页推荐歌单，这里把它们包装成分类，和其余真实分类一起展示。
const (
	SodaChartsCategory = "__soda_charts__" // 抖音热歌 · 汽水官方榜
	SodaMixCategory    = "__soda_mix__"    // 汽水发现页推荐歌单
)

const (
	sodaTopListTypeChart    = "chart"
	sodaTopListTypePlaylist = "playlist"
)

// DiscoverCategories 返回某音乐源的推荐分类目录。
// 汽水音乐会在真实分类之前补上「抖音热歌榜」「汽水推荐歌单」两个入口。
func (c *Catalog) DiscoverCategories(ctx context.Context, sourceID string) ([]model.PlaylistCategory, error) {
	src, ok := c.Source(sourceID)
	if !ok {
		return nil, fmt.Errorf("未知音乐源: %s", sourceID)
	}
	if src.PlaylistCategoriesFn == nil {
		return nil, fmt.Errorf("%s 不支持推荐歌单", src.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	cats, err := retry(ctx, 2, 400*time.Millisecond, src.PlaylistCategoriesFn,
		func(v []model.PlaylistCategory) bool { return len(v) > 0 })
	if src.ID == "soda" {
		// 真实分类失败时仍保留两个内置入口，保证推荐页有内容可看。
		return append(sodaExtraCategories(), cats...), nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s 推荐分类获取失败: %w", src.Name, err)
	}
	return cats, nil
}

// sodaExtraCategories 是汽水音乐额外暴露的两个推荐入口。
func sodaExtraCategories() []model.PlaylistCategory {
	return []model.PlaylistCategory{
		{
			ID: SodaChartsCategory, Name: "抖音热歌榜", Group: "推荐", Source: "soda",
			Extra: map[string]string{"virtual": "1", "kind": sodaTopListTypeChart},
		},
		{
			ID: SodaMixCategory, Name: "汽水推荐歌单", Group: "推荐", Source: "soda",
			Extra: map[string]string{"virtual": "1", "kind": sodaTopListTypePlaylist},
		},
	}
}

// CategoryPlaylists 返回某个推荐分类下的歌单列表。
func (c *Catalog) CategoryPlaylists(ctx context.Context, sourceID, categoryID string, limit int) ([]model.Playlist, error) {
	src, ok := c.Source(sourceID)
	if !ok {
		return nil, fmt.Errorf("未知音乐源: %s", sourceID)
	}
	if limit <= 0 {
		limit = 12
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// 汽水的两个虚拟分类来自官方榜单目录。
	if src.ID == "soda" && (categoryID == SodaChartsCategory || categoryID == SodaMixCategory) {
		return c.sodaTopListPlaylists(ctx, src, categoryID, limit)
	}
	if src.CategoryPlaylistsFn == nil {
		return nil, fmt.Errorf("%s 不支持推荐歌单", src.Name)
	}

	lists, err := retry(ctx, 2, 400*time.Millisecond,
		func() ([]model.Playlist, error) { return src.CategoryPlaylistsFn(categoryID, 1, limit) },
		func(v []model.Playlist) bool { return len(v) > 0 })
	if err != nil {
		return nil, fmt.Errorf("%s 推荐歌单获取失败: %w", src.Name, err)
	}
	for i := range lists {
		if strings.TrimSpace(lists[i].Source) == "" {
			lists[i].Source = src.ID
		}
	}
	if len(lists) > limit {
		lists = lists[:limit]
	}
	return lists, nil
}

// sodaTopListPlaylists 把汽水官方榜 / 发现页推荐歌单转成歌单结构。
func (c *Catalog) sodaTopListPlaylists(ctx context.Context, src *Source, categoryID string, limit int) ([]model.Playlist, error) {
	if src.TopListsFn == nil {
		return nil, fmt.Errorf("%s 不支持榜单目录", src.Name)
	}
	kind := sodaTopListTypeChart
	if categoryID == SodaMixCategory {
		kind = sodaTopListTypePlaylist
	}
	lists, err := retry(ctx, 2, 400*time.Millisecond, src.TopListsFn,
		func(v []model.TopList) bool { return len(v) > 0 })
	if err != nil {
		return nil, fmt.Errorf("%s 推荐歌单获取失败: %w", src.Name, err)
	}

	out := make([]model.Playlist, 0, limit)
	for _, tl := range lists {
		typ := tl.Extra["toplist_type"]
		if typ == "" {
			// 老接口不带 toplist_type，按是否内置官方榜判断。
			if tl.Extra["group"] == "汽水官方榜" {
				typ = sodaTopListTypeChart
			} else {
				typ = sodaTopListTypePlaylist
			}
		}
		if typ != kind {
			continue
		}
		out = append(out, model.Playlist{
			ID:          tl.ID,
			Name:        tl.Name,
			Cover:       tl.Cover,
			TrackCount:  tl.TrackCount,
			Description: tl.Description,
			Source:      src.ID,
			Link:        tl.Link,
			Extra:       tl.Extra,
		})
		if len(out) >= limit {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 暂时没有可用的推荐歌单", src.Name)
	}
	return out, nil
}

// PlaylistSongs 获取歌单歌曲，limit<=0 表示不截断。
func (c *Catalog) PlaylistSongs(ctx context.Context, sourceID, playlistID string, limit int) ([]Song, error) {
	src, ok := c.Source(sourceID)
	if !ok {
		return nil, fmt.Errorf("未知音乐源: %s", sourceID)
	}
	if src.PlaylistSongsFn == nil {
		return nil, fmt.Errorf("%s 不支持歌单歌曲", src.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()

	raw, err := retry(ctx, 2, 500*time.Millisecond,
		func() ([]model.Song, error) { return src.PlaylistSongsFn(playlistID) },
		nonEmptySongs)
	if err != nil {
		return nil, fmt.Errorf("%s 歌单歌曲获取失败: %w", src.Name, err)
	}
	if limit <= 0 {
		limit = len(raw)
	}
	return wrapAll(src, raw, limit), nil
}
