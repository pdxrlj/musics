package ui

import (
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/store"
)

// tickMsg 驱动播放进度刷新。
type tickMsg struct{}

// searchDoneMsg 聚合搜索完成。
type searchDoneMsg struct {
	keyword string
	songs   []catalog.Song
	errs    []catalog.SourceError
	err     error
}

// rankListsMsg 榜单目录加载完成。
type rankListsMsg struct {
	sourceID string
	lists    []model.TopList
	err      error
}

// rankSongsMsg 榜单歌曲加载完成。
type rankSongsMsg struct {
	listName string
	songs    []catalog.Song
	err      error
}

// libraryMsg 历史/收藏加载完成。
type libraryMsg struct {
	kind    libraryKind
	records []store.Record
	err     error
}

// favoriteKeysMsg 收藏键集合加载完成。
type favoriteKeysMsg struct {
	keys map[string]bool
	err  error
}

// favoriteToggledMsg 收藏状态变更完成。
type favoriteToggledMsg struct {
	song  catalog.Song
	added bool
	err   error
}

// opDoneMsg 通用操作结果（删除、清空等）。
type opDoneMsg struct {
	text string
	err  error
}

// lyricsMsg 歌词加载完成。
type lyricsMsg struct {
	key  string
	text string
	err  error
}
