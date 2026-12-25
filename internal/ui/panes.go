package ui

import (
	"sort"

	"charm.land/bubbles/v2/textinput"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
)

// libraryKind 区分历史与收藏两种列表。
type libraryKind string

const (
	kindHistory   libraryKind = "history"
	kindFavorites libraryKind = "favorites"
)

// hotListID 是排行榜里「热门单曲」这一虚拟榜单的 ID。
const hotListID = "__hot__"

// songList 是带光标与滚动位置的歌曲列表。
type songList struct {
	songs  []catalog.Song
	cursor int
	offset int
}

// Set 替换列表内容并回到顶部。
func (l *songList) Set(songs []catalog.Song) {
	l.songs = songs
	l.cursor = 0
	l.offset = 0
}

// SetKeepCursor 替换列表内容，并尽量把光标留在原来那首歌上。
func (l *songList) SetKeepCursor(songs []catalog.Song, visible int) {
	key := ""
	index := l.cursor
	if song, ok := l.Selected(); ok {
		key = song.Key()
	}
	l.Set(songs)
	if key != "" {
		for i, song := range l.songs {
			if song.Key() == key {
				l.cursor = i
				l.ensureVisible(visible)
				return
			}
		}
	}
	// 原歌曲不在列表里时，光标留在原位附近。
	if len(l.songs) > 0 {
		l.cursor = clampInt(index, 0, len(l.songs)-1)
		l.ensureVisible(visible)
	}
}

// RemoveKey 删除指定键的歌曲并修正光标。
func (l *songList) RemoveKey(key string) {
	for i, song := range l.songs {
		if song.Key() == key {
			l.RemoveAt(i)
			return
		}
	}
}

// Clear 清空列表。
func (l *songList) Clear() {
	l.songs = nil
	l.cursor = 0
	l.offset = 0
}

// Len 返回列表长度。
func (l *songList) Len() int { return len(l.songs) }

// Selected 返回当前选中的歌曲。
func (l *songList) Selected() (catalog.Song, bool) {
	if l.cursor < 0 || l.cursor >= len(l.songs) {
		return catalog.Song{}, false
	}
	return l.songs[l.cursor], true
}

// Move 移动光标并保证其可见。
func (l *songList) Move(delta, visible int) {
	if len(l.songs) == 0 {
		return
	}
	l.cursor = clampInt(l.cursor+delta, 0, len(l.songs)-1)
	l.ensureVisible(visible)
}

// MoveTo 跳转到指定下标。
func (l *songList) MoveTo(index, visible int) {
	if len(l.songs) == 0 {
		return
	}
	l.cursor = clampInt(index, 0, len(l.songs)-1)
	l.ensureVisible(visible)
}

// MoveTop 回到首行。
func (l *songList) MoveTop() {
	l.cursor = 0
	l.offset = 0
}

// MoveBottom 跳到末行。
func (l *songList) MoveBottom(visible int) {
	if len(l.songs) == 0 {
		return
	}
	l.cursor = len(l.songs) - 1
	l.ensureVisible(visible)
}

// RemoveAt 删除指定下标的歌曲并修正光标。
func (l *songList) RemoveAt(index int) {
	if index < 0 || index >= len(l.songs) {
		return
	}
	l.songs = append(l.songs[:index], l.songs[index+1:]...)
	if l.cursor >= len(l.songs) && l.cursor > 0 {
		l.cursor = len(l.songs) - 1
	}
}

func (l *songList) ensureVisible(visible int) {
	if visible <= 0 {
		return
	}
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+visible {
		l.offset = l.cursor - visible + 1
	}
	if l.offset < 0 {
		l.offset = 0
	}
}

// window 返回当前应渲染的下标区间。
func (l *songList) window(visible int) (int, int) {
	if visible <= 0 || len(l.songs) == 0 {
		return 0, 0
	}
	start := clampInt(l.offset, 0, len(l.songs))
	end := start + visible
	if end > len(l.songs) {
		end = len(l.songs)
	}
	return start, end
}

// searchPane 是搜索页的状态。
type searchPane struct {
	input     textinput.Model
	focus     bool
	sourceIdx int // -1 表示全部来源
	loading   bool
	keyword   string
	errs      []catalog.SourceError
	raw       []catalog.Song // 未排序的聚合结果
	sortMode  sortMode
	sortDesc  bool
	list      songList

	history         []string // 最近搜索关键词，最新的在最前
	hotWords        []string // 热门推荐搜索词（来自当前来源热歌）
	hotLabel        string   // 热门推荐来源名称
	hotTried        bool
	suggestSel      int
	suggestOff      int
	suggestBrowsing bool // 正在用上下键浏览建议（输入框内容由建议填充）
	suggestGeom     suggestionGeom
}

// suggestionGeom 记录搜索建议列表在屏幕上的位置，供鼠标命中。
type suggestionGeom struct {
	x0, x1 int
	y0     int
	count  int
	start  int
}

// sortMode 是搜索结果的排序方式。
type sortMode int

const (
	sortDefault sortMode = iota
	sortSource
	sortTitle
	sortDuration
	sortModeCount
)

var sortLabels = []string{"聚合", "来源", "歌名", "时长"}

// Label 返回排序方式的中文名。
func (s sortMode) Label() string {
	if int(s) < 0 || int(s) >= len(sortLabels) {
		return sortLabels[0]
	}
	return sortLabels[s]
}

// Arrow 返回排序方向的箭头。
func (s sortMode) Arrow(desc bool) string {
	if desc {
		return "↓"
	}
	return "↑"
}

// sortSongs 返回排序后的副本，不修改入参，且保持稳定排序。
func sortSongs(songs []catalog.Song, mode sortMode, desc bool) []catalog.Song {
	out := make([]catalog.Song, len(songs))
	copy(out, songs)
	if mode == sortDefault {
		if desc {
			for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
				out[i], out[j] = out[j], out[i]
			}
		}
		return out
	}

	less := func(i, j int) bool { return false }
	switch mode {
	case sortSource:
		less = func(i, j int) bool {
			if out[i].SourceName != out[j].SourceName {
				return out[i].SourceName < out[j].SourceName
			}
			return out[i].Title() < out[j].Title()
		}
	case sortTitle:
		less = func(i, j int) bool { return out[i].Title() < out[j].Title() }
	case sortDuration:
		less = func(i, j int) bool { return out[i].Duration < out[j].Duration }
	}
	sort.SliceStable(out, func(i, j int) bool {
		if desc {
			return less(j, i)
		}
		return less(i, j)
	})
	return out
}

// rankPane 是排行榜页的状态：左侧榜单目录，右侧榜单歌曲。
type rankPane struct {
	srcIdx   int
	lists    []model.TopList
	listSel  int
	listOff  int
	focus    int // 0=榜单目录 1=歌曲列表
	listName string
	songs    songList
	loading  bool
}

// pickerItem 是来源选择浮层里的一项；idx=-1 表示「全部来源」，
// note 非空表示该平台不支持当前页的能力（仅列出说明，确认后转到搜索页）。
type pickerItem struct {
	id   string
	name string
	idx  int
	note string // "无推荐" / "无榜单" / "仅搜索"
}

// pickerGeometry 记录浮层选项在屏幕上的位置，供鼠标命中。
type pickerGeometry struct {
	top   int // 第一个可见选项的整屏行号
	count int // 当前可见的选项数
	start int // 可见区从第几个选项开始（选项多于可显示行数时滚动）
}

// sourcePicker 是来源选择浮层的状态。
type sourcePicker struct {
	open   bool
	cursor int
	geom   pickerGeometry
}

// scrollWindow 按选中下标与滚动偏移计算可见区间，并把偏移修正到合法范围。
func scrollWindow(sel, off *int, total, visible int) (int, int) {
	if visible <= 0 || total == 0 {
		return 0, 0
	}
	if *sel < *off {
		*off = *sel
	}
	if *sel >= *off+visible {
		*off = *sel - visible + 1
	}
	if *off < 0 {
		*off = 0
	}
	start := clampInt(*off, 0, total)
	end := minInt(start+visible, total)
	return start, end
}

// libraryPane 是历史/收藏页的状态。
type libraryPane struct {
	kind    libraryKind
	list    songList
	loading bool
}
