// Package catalog 聚合多个音乐平台，提供搜索、榜单、取流、歌词与播放队列。
package catalog

import (
	"fmt"
	"net/url"

	"github.com/guohuiyuan/music-lib/bilibili"
	"github.com/guohuiyuan/music-lib/kugou"
	"github.com/guohuiyuan/music-lib/kuwo"
	"github.com/guohuiyuan/music-lib/migu"
	"github.com/guohuiyuan/music-lib/model"
	"github.com/guohuiyuan/music-lib/netease"
	"github.com/guohuiyuan/music-lib/qq"
	"github.com/guohuiyuan/music-lib/soda"
)

// Source 描述一个音乐平台及其能力，榜单字段为 nil 表示不支持排行榜。
type Source struct {
	ID    string // 内部标识，与歌曲的 SourceID 对应
	Name  string // 展示用全名
	Badge string // 列表中展示的短标签

	// EmptyHint 在「接口成功但结果为空」时补充给用户的提示，可为空。
	EmptyHint string

	SearchFn   func(keyword string) ([]model.Song, error)
	HotFn      func(limit int) ([]model.Song, error)
	TopListsFn func() ([]model.TopList, error)
	TopSongsFn func(listID string) ([]model.Song, error)
	StreamFn   func(song *model.Song) (string, error)
	LyricsFn   func(song *model.Song) (string, error)

	// 推荐歌单能力：分类 → 分类下的歌单 → 歌单歌曲。
	PlaylistCategoriesFn func() ([]model.PlaylistCategory, error)
	CategoryPlaylistsFn  func(categoryID string, page, limit int) ([]model.Playlist, error)
	PlaylistSongsFn      func(playlistID string) ([]model.Song, error)
}

// HasRanking 报告该平台是否支持排行榜。
func (s *Source) HasRanking() bool { return s.TopListsFn != nil && s.TopSongsFn != nil }

// HasDiscover 报告该平台是否支持推荐歌单（分类 + 歌单 + 歌曲）。
func (s *Source) HasDiscover() bool {
	return s.PlaylistCategoriesFn != nil && s.CategoryPlaylistsFn != nil && s.PlaylistSongsFn != nil
}

// sodaStream 取汽水音乐的整曲地址。
// 会员曲缺少应用签名时只会下发 30~60 秒试听片段，直接返回会被当成播放出错，
// 因此报错交给 ResolveStream 去其它源找完整版本。
func sodaStream(song *model.Song) (string, error) {
	info, err := soda.GetDownloadInfo(song)
	if err != nil {
		return "", err
	}
	if info.Preview {
		return "", fmt.Errorf("汽水音乐只下发了试听片段，会员曲目需要本机安装汽水音乐客户端或配置 QISHUI_SIGNER_URL")
	}
	link := info.URL
	if info.PlayAuth != "" {
		link += "#auth=" + url.QueryEscape(info.PlayAuth)
	}
	return link, nil
}

// DefaultSources 返回内置的音乐源，顺序即 UI 中的展示顺序。
func DefaultSources() []*Source {
	return []*Source{
		{
			ID: "kugou", Name: "酷狗音乐", Badge: "酷狗",
			SearchFn:   kugou.Search,
			HotFn:      kugou.GetHotSongs,
			TopListsFn: kugou.GetTopLists,
			TopSongsFn: kugou.GetTopListSongs,
			StreamFn:   kugou.GetDownloadURL,
			LyricsFn:   kugou.GetLyrics,

			PlaylistCategoriesFn: kugou.GetPlaylistCategories,
			CategoryPlaylistsFn:  kugou.GetCategoryPlaylists,
			PlaylistSongsFn:      kugou.GetPlaylistSongs,
		},
		{
			ID: "netease", Name: "网易云音乐", Badge: "网易",
			SearchFn:   netease.Search,
			HotFn:      netease.GetHotSongs,
			TopListsFn: netease.GetTopLists,
			TopSongsFn: netease.GetTopListSongs,
			StreamFn:   netease.GetDownloadURL,
			LyricsFn:   netease.GetLyrics,

			PlaylistCategoriesFn: netease.GetPlaylistCategories,
			CategoryPlaylistsFn:  netease.GetCategoryPlaylists,
			PlaylistSongsFn:      netease.GetPlaylistSongs,
		},
		{
			ID: "qq", Name: "QQ 音乐", Badge: "QQ",
			EmptyHint:  "未登录时 QQ 音乐只保留免费歌曲，可换个关键词或换源",
			SearchFn:   qq.Search,
			HotFn:      qq.GetHotSongs,
			TopListsFn: qq.GetTopLists,
			TopSongsFn: qq.GetTopListSongs,
			StreamFn:   qq.GetDownloadURL,
			LyricsFn:   qq.GetLyrics,

			PlaylistCategoriesFn: qq.GetPlaylistCategories,
			CategoryPlaylistsFn:  qq.GetCategoryPlaylists,
			PlaylistSongsFn:      qq.GetPlaylistSongs,
		},
		{
			ID: "kuwo", Name: "酷我音乐", Badge: "酷我",
			SearchFn:   kuwo.Search,
			HotFn:      kuwo.GetHotSongs,
			TopListsFn: kuwo.GetTopLists,
			TopSongsFn: kuwo.GetTopListSongs,
			StreamFn:   kuwo.GetDownloadURL,
			LyricsFn:   kuwo.GetLyrics,

			PlaylistCategoriesFn: kuwo.GetPlaylistCategories,
			CategoryPlaylistsFn:  kuwo.GetCategoryPlaylists,
			PlaylistSongsFn:      kuwo.GetPlaylistSongs,
		},
		{
			ID: "migu", Name: "咪咕音乐", Badge: "咪咕",
			SearchFn:   migu.Search,
			HotFn:      migu.GetHotSongs,
			TopListsFn: migu.GetTopLists,
			TopSongsFn: migu.GetTopListSongs,
			StreamFn:   migu.GetDownloadURL,
			LyricsFn:   migu.GetLyrics,
		},
		{
			ID: "soda", Name: "汽水音乐", Badge: "汽水",
			SearchFn:   soda.Search,
			HotFn:      soda.GetHotSongs,
			TopListsFn: soda.GetTopLists,
			TopSongsFn: soda.GetTopListSongs,
			StreamFn:   sodaStream,
			LyricsFn:   soda.GetLyrics,

			// 汽水发现页按 sub_channel_id 取推荐歌单；歌单与官方榜单共用 GetTopListSongs。
			PlaylistCategoriesFn: soda.GetPlaylistCategories,
			CategoryPlaylistsFn:  soda.GetCategoryPlaylists,
			PlaylistSongsFn:      soda.GetTopListSongs,
		},
		{
			// B 站没有官方榜单接口，只提供搜索与播放。
			ID: "bilibili", Name: "哔哩哔哩", Badge: "B站",
			SearchFn: bilibili.Search,
			StreamFn: bilibili.GetDownloadURL,
			LyricsFn: bilibili.GetLyrics,
		},
	}
}
