package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
	"music_demo/internal/store"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	// 测试环境本身可能跑在 WezTerm 里，清掉终端环境让协议探测结果确定。
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("WEZTERM_EXECUTABLE", "")
	t.Setenv("MUX", "")
	t.Setenv("WT_SESSION", "")
	t.Setenv("TMUX", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")

	db, err := store.Open(filepath.Join(t.TempDir(), "ui.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	app := New(catalog.New(), db, media.NewPlayer(catalog.New(), nil, 0.5))
	app.width = 110
	app.height = 34
	return app
}

func sampleSongs() []catalog.Song {
	return []catalog.Song{
		{
			SourceID: "kugou", SourceName: "酷狗音乐", SourceBadge: "酷狗", Rank: 1,
			Song: model.Song{ID: "1", Name: "晴天", Artist: "周杰伦", Duration: 269, Bitrate: 320, Ext: "mp3"},
		},
		{
			SourceID: "netease", SourceName: "网易云音乐", SourceBadge: "网易",
			Song: model.Song{
				ID: "2", Name: "恒星不忘 Forever Forever 超长歌名测试用例",
				Artist:   "周杰伦、言承旭、吴建豪、周渝民、五月天 阿信、一个特别长的合作名单",
				Duration: 285, Bitrate: 128, Ext: "mp3",
			},
		},
		{
			SourceID: "bilibili", SourceName: "哔哩哔哩", SourceBadge: "B站",
			Song: model.Song{ID: "3", Name: "夜曲", Artist: "", Duration: 0, Ext: "m4a"},
		},
	}
}

func TestViewFitsTerminalWidth(t *testing.T) {
	app := newTestApp(t)
	songs := sampleSongs()

	app.search.list.Set(songs)
	app.history.list.Set(songs)
	app.favs.list.Set(songs)
	app.rank.lists = []model.TopList{
		{ID: hotListID, Name: "热门单曲"},
		{ID: "8888", Name: "TOP500 这是一个很长的榜单名字用来测试截断"},
	}
	app.rank.songs.Set(songs)
	app.favorites[songs[0].Key()] = true

	tabs := []Tab{TabSearch, TabRank, TabHistory, TabFavorites}
	for _, tab := range tabs {
		app.tab = tab
		lines := strings.Split(app.viewContent(), "\n")
		if len(lines) != app.height {
			t.Fatalf("tab=%v 行数应为 %d，实际 %d", tab, app.height, len(lines))
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > app.width {
				t.Fatalf("tab=%v 第 %d 行宽度 %d 超过 %d：%q", tab, i+1, w, app.width, line)
			}
		}
	}
}

func TestViewWithEmptyState(t *testing.T) {
	app := newTestApp(t)
	for _, tab := range []Tab{TabSearch, TabRank, TabHistory, TabFavorites} {
		app.tab = tab
		out := app.viewContent()
		if strings.TrimSpace(out) == "" {
			t.Fatalf("tab=%v 渲染为空", tab)
		}
	}
}

func TestHelpOverlayRenders(t *testing.T) {
	app := newTestApp(t)
	app.showHelp = true
	out := app.viewContent()
	if !strings.Contains(out, "快捷键") {
		t.Fatal("帮助面板未渲染")
	}
	for _, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w > app.width {
			t.Fatalf("帮助面板越界: %d > %d", w, app.width)
		}
	}
}

func TestCursorStaysVisible(t *testing.T) {
	var list songList
	songs := sampleSongs()
	list.Set(songs)

	list.Move(2, 2)
	if list.offset != 1 {
		t.Fatalf("光标应带动滚动，offset=%d", list.offset)
	}
	list.Move(-5, 2)
	if list.cursor != 0 || list.offset != 0 {
		t.Fatalf("回到首行后 offset 应为 0，cursor=%d offset=%d", list.cursor, list.offset)
	}
}

func TestRowWidthMatchesLayout(t *testing.T) {
	app := newTestApp(t)
	layout := newRowLayout(108)
	song := sampleSongs()[1]
	row := app.renderRow(song, 0, layout, true, "", false)
	if w := lipgloss.Width(row); w != layout.width {
		t.Fatalf("行宽应为 %d，实际 %d", layout.width, w)
	}
}
