// Package catalog 聚合多个音乐平台，提供搜索、榜单、取流、歌词与播放队列。
package catalog

import (
	"fmt"
	"net/url"
	"strings"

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

	// 账号能力：仅支持扫码登录的平台非 nil。函数绑定在该平台的客户端实例上，
	// CheckLoginFn 成功后实例自身会保存 Cookie，后续调用自动带登录态。
	LoginFn      func() (*model.QRLoginSession, error)
	CheckLoginFn func(key string) (*model.QRLoginResult, error)
}

// HasRanking 报告该平台是否支持排行榜。
func (s *Source) HasRanking() bool { return s.TopListsFn != nil && s.TopSongsFn != nil }

// HasDiscover 报告该平台是否支持推荐歌单（分类 + 歌单 + 歌曲）。
func (s *Source) HasDiscover() bool {
	return s.PlaylistCategoriesFn != nil && s.CategoryPlaylistsFn != nil && s.PlaylistSongsFn != nil
}

// HasLogin 报告该平台是否支持扫码登录。
func (s *Source) HasLogin() bool { return s.LoginFn != nil && s.CheckLoginFn != nil }

// sodaStream 返回绑定到汽水实例的取流函数：会员曲缺少应用签名时只会下发
// 30~60 秒试听片段，直接返回会被当成播放出错，因此报错交给 ResolveStream
// 去其它源找完整版本。
func sodaStream(s *soda.Soda) func(*model.Song) (string, error) {
	return func(song *model.Song) (string, error) {
		info, err := s.GetDownloadInfo(song)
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
}

// DefaultSources 返回内置的音乐源（未登录），顺序即 UI 中的展示顺序。
func DefaultSources() []*Source { return buildSources(nil) }

// ApplyCookies 用 sourceID → cookie 重新创建各平台客户端，空 cookie 视为未登录。
// 它就地更新 *Source 的字段，已经持有的指针（包括播放器里的 Catalog）会一起生效。
func (c *Catalog) ApplyCookies(cookies map[string]string) {
	fresh := buildSources(cookies)
	byID := make(map[string]*Source, len(fresh))
	for _, src := range fresh {
		byID[src.ID] = src
	}
	for _, src := range c.sources {
		if next, ok := byID[src.ID]; ok {
			*src = *next
		}
	}
}

// buildSources 用各平台的 Cookie 创建实例，并把实例方法绑定到 Source 上。
// 包级函数用的是库里不可注入 Cookie 的默认实例，所以这里统一用 New(cookie)。
func buildSources(cookies map[string]string) []*Source {
	cookie := func(id string) string {
		if cookies == nil {
			return ""
		}
		return strings.TrimSpace(cookies[id])
	}
	kg := kugou.New(cookie("kugou"))
	ne := netease.New(cookie("netease"))
	qqm := qq.New(cookie("qq"))
	kw := kuwo.New(cookie("kuwo"))
	mg := migu.New(cookie("migu"))
	sd := soda.New(cookie("soda"))
	bi := bilibili.New(cookie("bilibili"))

	return []*Source{
		{
			ID: "kugou", Name: "酷狗音乐", Badge: "酷狗",
			SearchFn:   kg.Search,
			HotFn:      kg.GetHotSongs,
			TopListsFn: kg.GetTopLists,
			TopSongsFn: kg.GetTopListSongs,
			StreamFn:   kg.GetDownloadURL,
			LyricsFn:   kg.GetLyrics,

			PlaylistCategoriesFn: kg.GetPlaylistCategories,
			CategoryPlaylistsFn:  kg.GetCategoryPlaylists,
			PlaylistSongsFn:      kg.GetPlaylistSongs,

			LoginFn:      kg.CreateQRLogin,
			CheckLoginFn: kg.CheckQRLogin,
		},
		{
			ID: "netease", Name: "网易云音乐", Badge: "网易",
			SearchFn:   ne.Search,
			HotFn:      ne.GetHotSongs,
			TopListsFn: ne.GetTopLists,
			TopSongsFn: ne.GetTopListSongs,
			StreamFn:   ne.GetDownloadURL,
			LyricsFn:   ne.GetLyrics,

			PlaylistCategoriesFn: ne.GetPlaylistCategories,
			CategoryPlaylistsFn:  ne.GetCategoryPlaylists,
			PlaylistSongsFn:      ne.GetPlaylistSongs,

			LoginFn:      ne.CreateQRLogin,
			CheckLoginFn: ne.CheckQRLogin,
		},
		{
			ID: "qq", Name: "QQ 音乐", Badge: "QQ",
			EmptyHint:  "未登录时 QQ 音乐只保留免费歌曲，可换个关键词或换源；按 u 扫码登录可解锁更多内容",
			SearchFn:   qqm.Search,
			HotFn:      qqm.GetHotSongs,
			TopListsFn: qqm.GetTopLists,
			TopSongsFn: qqm.GetTopListSongs,
			StreamFn:   qqm.GetDownloadURL,
			LyricsFn:   qqm.GetLyrics,

			PlaylistCategoriesFn: qqm.GetPlaylistCategories,
			CategoryPlaylistsFn:  qqm.GetCategoryPlaylists,
			PlaylistSongsFn:      qqm.GetPlaylistSongs,

			LoginFn:      qqm.CreateQRLogin,
			CheckLoginFn: qqm.CheckQRLogin,
		},
		{
			ID: "kuwo", Name: "酷我音乐", Badge: "酷我",
			SearchFn:   kw.Search,
			HotFn:      kw.GetHotSongs,
			TopListsFn: kw.GetTopLists,
			TopSongsFn: kw.GetTopListSongs,
			StreamFn:   kw.GetDownloadURL,
			LyricsFn:   kw.GetLyrics,

			PlaylistCategoriesFn: kw.GetPlaylistCategories,
			CategoryPlaylistsFn:  kw.GetCategoryPlaylists,
			PlaylistSongsFn:      kw.GetPlaylistSongs,
		},
		{
			ID: "migu", Name: "咪咕音乐", Badge: "咪咕",
			SearchFn:   mg.Search,
			HotFn:      mg.GetHotSongs,
			TopListsFn: mg.GetTopLists,
			TopSongsFn: mg.GetTopListSongs,
			StreamFn:   mg.GetDownloadURL,
			LyricsFn:   mg.GetLyrics,
		},
		{
			ID: "soda", Name: "汽水音乐", Badge: "汽水",
			SearchFn:   sd.Search,
			HotFn:      sd.GetHotSongs,
			TopListsFn: sd.GetTopLists,
			TopSongsFn: sd.GetTopListSongs,
			StreamFn:   sodaStream(sd),
			LyricsFn:   sd.GetLyrics,

			// 汽水发现页按 sub_channel_id 取推荐歌单；歌单与官方榜单共用 GetTopListSongs。
			PlaylistCategoriesFn: sd.GetPlaylistCategories,
			CategoryPlaylistsFn:  sd.GetCategoryPlaylists,
			PlaylistSongsFn:      sd.GetTopListSongs,
		},
		{
			// B 站没有官方榜单接口，只提供搜索与播放。
			ID: "bilibili", Name: "哔哩哔哩", Badge: "B站",
			SearchFn: bi.Search,
			StreamFn: bi.GetDownloadURL,
			LyricsFn: bi.GetLyrics,

			LoginFn:      bi.CreateQRLogin,
			CheckLoginFn: bi.CheckQRLogin,
		},
	}
}
