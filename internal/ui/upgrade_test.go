package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

func runeKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func clickAt(x, y int) tea.MouseClickMsg {
	return tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y}
}

// loadSample 让四个页面都持有同一批测试歌曲。
func loadSample(app *App) []catalog.Song {
	songs := sampleSongs()
	app.search.raw = songs
	app.applySearchSort("")
	app.history.list.Set(songs)
	app.favs.list.Set(songs)
	app.rank.lists = []model.TopList{
		{ID: hotListID, Name: "热门单曲"},
		{ID: "8888", Name: "TOP500 这是一个很长的榜单名字用来测试截断"},
	}
	app.rank.listName = "热门单曲"
	app.rank.songs.Set(songs)
	app.favorites[songs[0].Key()] = true
	return songs
}

// TestViewFitsTerminalAllPages 校验各种窗口尺寸下每一页都不越界、行数恰好等于终端高度。
func TestViewFitsTerminalAllPages(t *testing.T) {
	sizes := [][2]int{{120, 40}, {110, 34}, {100, 30}, {80, 24}, {64, 22}, {50, 18}, {40, 15}}

	for _, size := range sizes {
		app := newTestApp(t)
		app.width, app.height = size[0], size[1]
		app.search.input.SetWidth(clampInt(size[0]-28, 20, 64))
		songs := loadSample(app)

		scenarios := map[string]func(){
			"搜索": func() {
				app.tab = TabSearch
				app.search.history = []string{"周杰伦", "晴天"}
				app.search.hotWords = []string{"稻香"}
			},
			"搜索建议-输入中": func() {
				app.tab = TabSearch
				app.search.history = []string{"周杰伦", "晴天"}
				app.search.hotWords = []string{"稻香"}
				app.search.focus = true
				app.search.input.SetValue("周")
			},
			"排行目录": func() {
				app.tab = TabRank
				app.rank.focus = 0
			},
			"排行歌曲": func() {
				app.tab = TabRank
				app.rank.focus = 1
			},
			"历史": func() { app.tab = TabHistory },
			"收藏": func() { app.tab = TabFavorites },
			"设置": func() { app.tab = TabSettings },
			"帮助": func() {
				app.tab = TabSearch
				app.showHelp = true
			},
			"错误": func() {
				app.tab = TabSearch
				app.lastErr = "下载音频失败: dial tcp: 连接被拒绝"
				app.showError = true
			},
			"详情": func() {
				app.tab = TabSearch
				app.detail.open = true
				app.detail.song = songs[1]
				app.detail.lyrics = "[ti:恒星不忘]\n[00:01.20]第一行歌词测试\n[00:02.30]第二行歌词测试"
			},
			"详情无歌词": func() {
				app.tab = TabSearch
				app.detail.open = true
				app.detail.song = songs[2]
				app.detail.errMsg = "该来源没有提供歌词"
			},
		}

		for name, setup := range scenarios {
			app.showHelp, app.showError, app.detail.open = false, false, false
			app.search.history, app.search.hotWords = nil, nil
			app.search.focus, app.search.keyword, app.search.suggestBrowsing = false, "", false
			app.search.input.SetValue("")
			app.search.input.Blur()
			setup()

			lines := strings.Split(app.viewContent(), "\n")
			if len(lines) != app.height {
				t.Fatalf("%dx%d %s 页行数应为 %d，实际 %d", size[0], size[1], name, app.height, len(lines))
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w > app.width {
					t.Fatalf("%dx%d %s 页第 %d 行宽度 %d 超过 %d：%q",
						size[0], size[1], name, i+1, w, app.width, line)
				}
			}
		}
	}
}

// TestCoverKeepsRequestedSize 校验每个来源的 ASCII 封面都严格等于请求尺寸。
func TestCoverKeepsRequestedSize(t *testing.T) {
	ids := []string{"", "kugou", "netease", "qq", "kuwo", "migu", "bilibili", "library", "unknown"}
	sizes := [][2]int{{9, 3}, {11, 5}, {13, 4}, {21, 7}, {30, 9}}

	for _, id := range ids {
		for _, size := range sizes {
			lines := cover(id, size[0], size[1])
			if len(lines) != size[1] {
				t.Fatalf("来源 %q 封面高度应为 %d，实际 %d", id, size[1], len(lines))
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != size[0] {
					t.Fatalf("来源 %q 封面第 %d 行宽度应为 %d，实际 %d：%q", id, i+1, size[0], w, line)
				}
			}
		}
	}

	seen := map[string]bool{}
	for _, id := range ids[:len(ids)-1] {
		art := strings.Join(cover(id, 21, 7), "\n")
		if seen[art] {
			t.Fatalf("来源 %q 的封面与其他来源重复", id)
		}
		seen[art] = true
	}
}

// TestRowLayoutNeverExceedsWidth 校验任意宽度下列头与数据行都不撑破可用宽度。
func TestRowLayoutNeverExceedsWidth(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[1]

	// 行结构的最小宽度是 前导 10 + 间隔 2 + 时长 5 = 17。
	for width := 17; width <= 140; width++ {
		layout := newRowLayout(width)
		if layout.width != width {
			t.Fatalf("宽度 %d 时 layout.width=%d", width, layout.width)
		}
		if w := lipgloss.Width(app.renderRow(song, 0, layout, true, "", false)); w != width {
			t.Fatalf("宽度 %d 时数据行宽 %d", width, w)
		}
	}

	// 列头受到 20 列的下限保护，因此从 22 列开始校验。
	for width := 22; width <= 140; width++ {
		head := app.viewColumnHeader(width)
		if w := lipgloss.Width(head); w != newRowLayout(width-2).width {
			t.Fatalf("宽度 %d 时列头宽 %d", width, w)
		}
	}
}

// TestSortSongsModes 校验四种排序方式与方向。
func TestSortSongsModes(t *testing.T) {
	songs := []catalog.Song{
		{SourceID: "kugou", SourceName: "酷狗音乐", Song: model.Song{ID: "1", Name: "b曲", Duration: 300}},
		{SourceID: "netease", SourceName: "网易云音乐", Song: model.Song{ID: "2", Name: "a曲", Duration: 100}},
		{SourceID: "kugou", SourceName: "酷狗音乐", Song: model.Song{ID: "3", Name: "c曲", Duration: 200}},
	}

	bySource := sortSongs(songs, sortSource, false)
	if bySource[0].SourceName != "酷狗音乐" && bySource[0].SourceName != "网易云音乐" {
		t.Fatalf("按来源排序结果不符: %v", bySource)
	}
	for i := 1; i < len(bySource); i++ {
		if bySource[i-1].SourceName > bySource[i].SourceName {
			t.Fatalf("来源列未按升序排列: %v", bySource)
		}
	}
	// 同来源内部按歌名排序，保证排序稳定可预期。
	if bySource[1].SourceName == bySource[2].SourceName && bySource[1].Title() > bySource[2].Title() {
		t.Fatalf("同来源内部应按歌名排序: %v", bySource)
	}

	byTitle := sortSongs(songs, sortTitle, false)
	if byTitle[0].Title() != "a曲" || byTitle[2].Title() != "c曲" {
		t.Fatalf("按歌名排序结果不符: %v", byTitle)
	}

	byDur := sortSongs(songs, sortDuration, true)
	if byDur[0].Duration != 300 || byDur[2].Duration != 100 {
		t.Fatalf("按时长倒序结果不符: %v", byDur)
	}

	def := sortSongs(songs, sortDefault, false)
	for i := range songs {
		if def[i].Key() != songs[i].Key() {
			t.Fatalf("默认排序应保持原始顺序: %v", def)
		}
	}
	rev := sortSongs(songs, sortDefault, true)
	if rev[0].Key() != songs[2].Key() {
		t.Fatalf("默认倒序应完全反转: %v", rev)
	}
	// 排序不能改动入参。
	if songs[0].Key() != "kugou:1" {
		t.Fatalf("排序修改了原始切片: %v", songs)
	}
}

// TestSortKeepsCursorOnSameSong 校验切换排序后光标仍停在原来那首歌上。
func TestSortKeepsCursorOnSameSong(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabSearch

	app.search.list.MoveTo(1, app.listRows())
	want := songs[1].Key()
	if got := selectedKey(&app.search.list); got != want {
		t.Fatalf("初始光标不在第 2 首: %s", got)
	}

	app.cycleSortCmd(false)
	if app.search.sortMode != sortSource {
		t.Fatalf("排序方式应切到来源，实际 %v", app.search.sortMode)
	}
	if got := selectedKey(&app.search.list); got != want {
		t.Fatalf("切换排序后光标应停在 %s，实际 %s", want, got)
	}

	app.cycleSortCmd(true)
	if !app.search.sortDesc {
		t.Fatal("方向应切换为降序")
	}
	if got := selectedKey(&app.search.list); got != want {
		t.Fatalf("切换方向后光标应停在 %s，实际 %s", want, got)
	}

	// 列表已重排：降序下来源应逐行不增。
	for i := 1; i < app.search.list.Len(); i++ {
		if app.search.list.songs[i-1].SourceName < app.search.list.songs[i].SourceName {
			t.Fatalf("降序后来源顺序不对: %s < %s",
				app.search.list.songs[i-1].SourceName, app.search.list.songs[i].SourceName)
		}
	}
}

// TestSortChipVisible 校验排序状态在界面上可见。
func TestSortChipVisible(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	if out := app.viewContent(); !strings.Contains(out, "排序 聚合↑") {
		t.Fatal("搜索页应展示当前排序状态")
	}
	app.cycleSortCmd(false)
	app.cycleSortCmd(true)
	if out := app.viewContent(); !strings.Contains(out, "排序 来源↓") {
		t.Fatal("切换后应展示新的排序状态")
	}
}

// TestHeaderSpansHitTabs 校验导航项（侧边栏或窄屏标签）的鼠标命中区间与渲染位置一致。
func TestHeaderSpansHitTabs(t *testing.T) {
	app := newTestApp(t)
	spans := app.navSpans()
	if len(spans) != len(tabTitles) {
		t.Fatalf("标签命中区应为 %d 个，实际 %d", len(tabTitles), len(spans))
	}
	for i, span := range spans {
		if span.tab != Tab(i) {
			t.Fatalf("第 %d 个命中区对应标签错误: %v", i, span.tab)
		}
		if span.x1 < span.x0 {
			t.Fatalf("标签 %d 区间非法: %d-%d", i, span.x0, span.x1)
		}
		if i > 0 && span.y0 == spans[i-1].y0 && span.x0 <= spans[i-1].x1 {
			t.Fatalf("标签 %d 区间与上一个重叠: %d <= %d", i, span.x0, spans[i-1].x1)
		}
	}

	// 点第 5 个导航项（收藏）应切页。
	target := spans[4]
	midX := (target.x0 + target.x1) / 2
	midY := (target.y0 + target.y1) / 2
	app.handleMouse(clickAt(midX, midY))
	if app.tab != TabFavorites {
		t.Fatalf("点击导航项后应切到收藏页，实际 %v", app.tab)
	}
}

// TestMouseClickSelectsRowAndOpensDetail 校验点行选中、双击进入详情、滚轮滚动。
func TestMouseClickSelectsRowAndOpensDetail(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabSearch

	ox, _ := app.mainOrigin()
	x := ox + 6
	y := app.listTop() + 2
	app.mouse = mouseState{}
	app.handleMouse(clickAt(x, y))
	if app.search.list.cursor != 2 || app.detail.open {
		t.Fatalf("单击应选中且不打开详情: cursor=%d open=%v", app.search.list.cursor, app.detail.open)
	}
	app.handleMouse(clickAt(x, y))
	if !app.detail.open {
		t.Fatal("同一行双击应进入详情页")
	}
	if app.detail.song.Key() != songs[2].Key() {
		t.Fatalf("详情页歌曲不对: %s", app.detail.song.Key())
	}
}

// TestMouseWheelScrollsList 校验滚轮滚动列表。
func TestMouseWheelScrollsList(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	app.handleMouse(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if app.search.list.cursor != 2 {
		t.Fatalf("滚轮向下后光标应为 2，实际 %d", app.search.list.cursor)
	}
	app.handleMouse(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if app.search.list.cursor != 0 {
		t.Fatalf("滚轮向上后光标应回到 0，实际 %d", app.search.list.cursor)
	}
}

// TestRankHintOnFirstEntry 校验首次进入排行榜会给出引导提示。
func TestRankHintOnFirstEntry(t *testing.T) {
	app := newTestApp(t)
	if !app.needRankHint {
		t.Fatal("新库首次启动应需要排行榜引导")
	}
	app.tab = TabRank
	app.ensureTabLoaded()
	if app.needRankHint {
		t.Fatal("提示后应标记已引导")
	}
	if !strings.Contains(app.noticeText, "排行") || !strings.Contains(app.noticeText, "榜单") {
		t.Fatalf("引导提示应说明排行榜入口，实际 %q", app.noticeText)
	}
	if got := app.store.Setting("hint_rank"); got != "1" {
		t.Fatalf("引导状态应持久化，实际 %q", got)
	}

	// 第二次进入不再重复提示。
	app.setNotice("")
	app.tab = TabRank
	app.ensureTabLoaded()
	if app.noticeText != "" {
		t.Fatalf("已引导过不应再次提示: %q", app.noticeText)
	}
}

// TestLyricLinesCleansLRC 校验歌词清洗。
func TestLyricLinesCleansLRC(t *testing.T) {
	raw := "[ti:标题]\n[ar:歌手]\n[00:01.20]第一行\n[00:04.50][00:09.00]第二行\n\n[00:12.00]"
	got := lyricLines(raw)
	want := []string{"第一行", "第二行"}
	if len(got) != len(want) {
		t.Fatalf("歌词行数应为 %d，实际 %d：%v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 行歌词应为 %q，实际 %q", i+1, want[i], got[i])
		}
	}
	if lines := lyricLines("   "); lines != nil {
		t.Fatalf("空歌词应返回 nil，实际 %v", lines)
	}
}

// TestDetailPageShowsSongInfo 校验二级页展示完整信息并能返回上一级。
func TestDetailPageShowsSongInfo(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabSearch
	song := songs[0]

	app.search.list.MoveTo(0, app.listRows())
	app.handleKey(runeKey('i'))
	if !app.detail.open {
		t.Fatal("按 i 应进入详情页")
	}
	app.detail.lyrics = "[00:01.00]第一行歌词"
	app.detail.loading = false

	out := app.viewContent()
	for _, want := range []string{"歌曲详情", song.Title(), song.Singer(), "来源", "酷狗", "04:29", "320k", "MP3", "歌词", "第一行歌词", "enter 播放", "f 收藏", "a 加队列"} {
		if !strings.Contains(out, want) {
			t.Fatalf("详情页缺少 %q", want)
		}
	}

	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.detail.open {
		t.Fatal("esc 应返回列表")
	}
}

// fakePlayer 记录空格暂停等调用的假播放器。
type fakePlayer struct {
	status     media.Status
	toggles    int
	prefetched []string
	played     []string
}

func (f *fakePlayer) Play(_ context.Context, s catalog.Song) {
	f.played = append(f.played, s.Key())
}
func (f *fakePlayer) Prefetch(_ context.Context, s catalog.Song) {
	f.prefetched = append(f.prefetched, s.Key())
}
func (f *fakePlayer) Toggle()              { f.toggles++ }
func (f *fakePlayer) Seek(time.Duration)   {}
func (f *fakePlayer) SeekTo(time.Duration) {}
func (f *fakePlayer) SetVolume(float64)    {}
func (f *fakePlayer) Volume() float64      { return 0.7 }
func (f *fakePlayer) Status() media.Status { return f.status }
func (f *fakePlayer) AudioError() string   { return "" }

// TestSpaceTogglesPlaybackOnAllPages 校验空格键在列表页、播放页、详情页都能暂停/继续。
// Bubble Tea 对空格键的 String() 是 " "（不是 "space"），只写 "space" 会让该页空格无效。
func TestSpaceTogglesPlaybackOnAllPages(t *testing.T) {
	app := newTestApp(t)
	fake := &fakePlayer{}
	app.player = fake
	songs := loadSample(app)
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}

	// 列表页。
	app.Update(space)

	// 播放页。
	app.now.open = true
	app.now.song = songs[0]
	app.Update(space)

	// 详情页。
	app.now.open = false
	app.detail.open = true
	app.detail.song = songs[0]
	app.Update(space)

	if fake.toggles != 3 {
		t.Fatalf("三个页面的空格键都应切换播放/暂停，实际触发 %d 次", fake.toggles)
	}
}

// TestSidebarNowPlayingHidesSource 校验侧栏「正在播放」卡片只显示歌名与歌手，不再显示来源标签。
func TestSidebarNowPlayingHidesSource(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[0] // 来源：酷狗
	app.player = &fakePlayer{status: media.Status{Song: &song, State: media.StatePlaying}}
	out := strings.Join(app.sidebarBottom(22), "\n")
	if !strings.Contains(out, "晴天") || !strings.Contains(out, "周杰伦") {
		t.Fatalf("侧栏应显示歌名与歌手: %q", out)
	}
	if strings.Contains(out, "酷狗") {
		t.Fatalf("侧栏正在播放卡片不应显示来源标签: %q", out)
	}
}

// TestDetailFavoriteToggle 校验详情页里收藏后界面状态同步。
func TestDetailFavoriteToggle(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.detail.open = true
	app.detail.song = songs[1]

	app.handleDetailKey("f")
	// 异步命令，直接执行它拿到结果。
	cmd := app.toggleFavoriteOf(songs[1])
	if cmd == nil {
		t.Fatal("收藏命令不应为空")
	}
	if msg, ok := cmd().(favoriteToggledMsg); !ok || msg.err != nil || !msg.added {
		t.Fatalf("收藏应成功: %#v", msg)
	}
	app.onFavoriteToggled(favoriteToggledMsg{song: songs[1], added: true})
	if !app.favorites[songs[1].Key()] {
		t.Fatal("收藏后内存状态应更新")
	}
	if out := app.viewContent(); !strings.Contains(out, "已收藏") {
		t.Fatal("详情页应展示已收藏状态")
	}
}

// TestErrorOverlayShowsReason 校验播放失败原因能在界面上看到。
func TestErrorOverlayShowsReason(t *testing.T) {
	app := newTestApp(t)
	app.lastErr = "下载音频失败: dial tcp 127.0.0.1:80: connectex: 由于目标计算机积极拒绝，无法连接"
	app.handleKey(runeKey('e'))
	if !app.showError {
		t.Fatal("有错误记录时按 e 应打开错误说明")
	}
	out := app.viewContent()
	for _, want := range []string{"播放失败", "原因", "下载音频失败", "排查"} {
		if !strings.Contains(out, want) {
			t.Fatalf("错误页缺少 %q", want)
		}
	}
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.showError {
		t.Fatal("esc 应关闭错误页")
	}
}

// TestSearchSourceCardShowsArt 校验搜索页空列表时的来源预览卡片带有 ASCII 封面与来源名。
func TestSearchSourceCardShowsArt(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch
	app.search.list.Clear() // 预览条此时展示当前搜索来源

	out := app.viewContent()
	if !strings.Contains(out, "全部来源") || !strings.Contains(out, "ALL") || !strings.Contains(out, "╭") {
		t.Fatalf("搜索页应展示全部来源的 ASCII 封面")
	}

	app.search.sourceIdx = 0 // 第一个来源
	out = app.viewContent()
	src := app.sources[0]
	if !strings.Contains(out, src.Name) {
		t.Fatalf("切换来源后应展示来源名 %q", src.Name)
	}
	art := artFor(src.ID)
	if !strings.Contains(out, art.Name) {
		t.Fatalf("切换来源后应展示该来源封面 %q", art.Name)
	}
}

// TestEscapeGoesBackStepByStep 校验 esc 逐级回退，并在最外层连按两次退出。
func TestEscapeGoesBackStepByStep(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	app.handleKey(runeKey('4'))
	if app.tab != TabHistory {
		t.Fatalf("按 4 应切到历史页，实际 %v", app.tab)
	}

	// 第一次 esc：回到上一个标签页。
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.tab != TabSearch {
		t.Fatalf("esc 应回到搜索页，实际 %v", app.tab)
	}
	if !strings.Contains(app.noticeText, "已返回") {
		t.Fatalf("回退后应有提示，实际 %q", app.noticeText)
	}

	// 第二次 esc：进入二次确认，不应直接退出。
	_, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("根层第一次 esc 不应退出程序")
		}
	}
	if !strings.Contains(app.noticeText, "再按一次") {
		t.Fatalf("应提示再按一次退出，实际 %q", app.noticeText)
	}

	// 第三次 esc：退出。
	_, cmd = app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("连按两次 esc 应返回退出命令")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("应返回 tea.Quit，实际 %T", cmd())
	}
}

// TestEscapeBlursSearchInput 校验输入模式下 esc 只退出输入。
func TestEscapeBlursSearchInput(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.focus = true
	app.search.input.Focus()

	_, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.search.focus {
		t.Fatal("esc 应退出输入模式")
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("退出输入不应退出程序")
		}
	}
	if !strings.Contains(app.noticeText, "已退出输入") {
		t.Fatalf("退出输入后应有提示，实际 %q", app.noticeText)
	}
}

// TestEscapeAfterMouseTabSwitch 校验鼠标切页后 esc 能回到原页面。
func TestEscapeAfterMouseTabSwitch(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	spans := app.navSpans()
	target := spans[2]
	app.handleMouse(clickAt((target.x0+target.x1)/2, (target.y0+target.y1)/2))
	if app.tab != TabRank {
		t.Fatalf("点击导航项应切到排行页，实际 %v", app.tab)
	}

	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.tab != TabSearch {
		t.Fatalf("esc 应回到搜索页，实际 %v", app.tab)
	}
}

// TestStatusBarAlwaysShowsQuitHint 校验底部任何状态下都能看到退出方式。
func TestStatusBarAlwaysShowsQuitHint(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	if out := app.viewContent(); !strings.Contains(out, "q 退出") {
		t.Fatal("默认状态应显示 q 退出")
	}
	app.setNotice("「周杰伦」找到 3 首")
	if out := app.viewContent(); !strings.Contains(out, "q 退出") {
		t.Fatal("有临时提示时仍应显示 q 退出")
	}
	app.search.focus = true
	if out := app.viewContent(); !strings.Contains(out, "q 退出") {
		t.Fatal("输入模式下仍应显示 q 退出")
	}
}

// TestEscapeConfirmCancelledByOtherKey 校验中途按其他键会重置退出确认。
func TestEscapeConfirmCancelledByOtherKey(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc}) // 进入确认态
	app.handleKey(runeKey('j'))                      // 中途按别的键

	_, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("中途按过其他键后，单次 esc 不应退出")
		}
	}
	if !strings.Contains(app.noticeText, "再按一次") {
		t.Fatalf("应重新提示再按一次退出，实际 %q", app.noticeText)
	}
}

// TestSourcePickerSwitchesRankSource 校验排行页能通过浮层选择来源。
func TestSourcePickerSwitchesRankSource(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabRank
	app.rank.focus = 0
	if len(app.rankSources) < 2 {
		t.Skip("需要至少两个支持榜单的音乐源")
	}
	app.rank.srcIdx = 0

	app.handleKey(runeKey('s'))
	if !app.picker.open {
		t.Fatal("按 s 应打开来源选择浮层")
	}
	if app.picker.cursor != 0 {
		t.Fatalf("浮层初始光标应停在当前来源，实际 %d", app.picker.cursor)
	}

	app.handleKey(runeKey('j'))
	_, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.picker.open {
		t.Fatal("enter 确认后应关闭浮层")
	}
	if app.rank.srcIdx != 1 {
		t.Fatalf("应切到第 2 个来源，实际 %d", app.rank.srcIdx)
	}
	if len(app.rank.lists) != 0 {
		t.Fatal("切源后应清空旧榜单")
	}
	if !strings.Contains(app.noticeText, app.rankSources[1].Name) {
		t.Fatalf("应提示新来源，实际 %q", app.noticeText)
	}
	if cmd == nil {
		t.Fatal("切源后应触发榜单重新加载")
	}
}

// TestSourcePickerCancelWithEsc 校验 esc 只关闭浮层，不退出程序也不改来源。
func TestSourcePickerCancelWithEsc(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabRank
	app.rank.srcIdx = 0

	app.handleKey(runeKey('s'))
	if !app.picker.open {
		t.Fatal("按 s 应打开浮层")
	}
	_, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.picker.open {
		t.Fatal("esc 应关闭浮层")
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("关闭浮层不应退出程序")
		}
	}
	if app.rank.srcIdx != 0 {
		t.Fatalf("取消不应改变来源，实际 %d", app.rank.srcIdx)
	}
}

// TestSourcePickerSearchSelectsSource 校验搜索页能选到具体来源。
func TestSourcePickerSearchSelectsSource(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch
	app.search.sourceIdx = -1

	app.handleKey(runeKey('s'))
	if !app.picker.open {
		t.Fatal("按 s 应打开浮层")
	}
	if items := app.pickerItems(); len(items) == 0 || items[0].idx != -1 {
		t.Fatal("搜索页第一项应是「全部来源」")
	}
	app.handleKey(runeKey('j'))
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if app.search.sourceIdx != 0 {
		t.Fatalf("应选中第一个音乐源，实际 %d", app.search.sourceIdx)
	}
}

// TestRankPaneShowsSourceSwitcher 校验左栏能看到换源入口与当前位置。
func TestRankPaneShowsSourceSwitcher(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabRank
	app.rank.srcIdx = 0

	out := app.viewContent()
	if !strings.Contains(out, "s 换源") {
		t.Fatal("排行页左栏应提示 s 换源")
	}
	pos := "1/" + strconv.Itoa(len(app.rankSources))
	if !strings.Contains(out, pos) {
		t.Fatalf("左栏应显示来源位置 %q", pos)
	}
}

// TestClickRankSourceCardOpensPicker 校验点击排行页来源胶囊能切换来源。
func TestClickRankSourceCardOpensPicker(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabRank
	app.rank.srcIdx = 0
	if len(app.rankSources) < 2 {
		t.Skip("需要至少两个支持榜单的音乐源")
	}

	_ = app.viewContent() // 渲染一次，登记页头来源胶囊的命中区
	if len(app.rankGeom.chips) < 2 {
		t.Fatalf("页头应登记至少 2 个来源胶囊，实际 %d", len(app.rankGeom.chips))
	}
	chip := app.rankGeom.chips[1]
	_, cmd := app.handleMouse(clickAt((chip.x0+chip.x1)/2, chip.y))
	if cmd == nil {
		t.Fatal("点击来源胶囊应触发榜单重新加载")
	}
	if app.rank.srcIdx != 1 {
		t.Fatalf("点击第 2 个来源胶囊后应切到该来源，实际 %d", app.rank.srcIdx)
	}
}

// TestClickSearchSourceCardOpensPicker 校验搜索页点封面也能换源。
func TestClickSearchSourceCardOpensPicker(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	_ = app.viewContent() // 渲染一次，登记导航与主内容区几何
	x0, x1, y0, y1, ok := app.searchHeroRect()
	if !ok {
		t.Fatal("当前尺寸下搜索页应显示预览条")
	}
	app.handleMouse(clickAt((x0+x1)/2, (y0+y1)/2))
	if !app.picker.open {
		t.Fatal("点击搜索页来源封面应打开选择浮层")
	}
}

// TestClickPickerRowSelectsSource 校验鼠标点选项行可以直接确认。
func TestClickPickerRowSelectsSource(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabRank
	app.rank.srcIdx = 0
	if len(app.rankSources) < 2 {
		t.Skip("需要至少两个支持榜单的音乐源")
	}

	app.openSourcePicker()
	_ = app.viewContent() // 先渲染一次，浮层才有鼠标命中坐标
	if app.picker.geom.count != len(app.pickerItems()) {
		t.Fatalf("浮层应记录 %d 个选项，实际 %d", len(app.pickerItems()), app.picker.geom.count)
	}

	app.handleMouse(clickAt(40, app.picker.geom.top+1))
	if app.picker.open {
		t.Fatal("点击选项后应关闭浮层")
	}
	if app.rank.srcIdx != 1 {
		t.Fatalf("应选中第 2 个来源，实际 %d", app.rank.srcIdx)
	}
}

// TestSourcePickerFitsTerminal 校验浮层在各尺寸下不越界、不改变总行数。
func TestSourcePickerFitsTerminal(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {110, 34}, {80, 24}, {50, 18}, {40, 15}} {
		app := newTestApp(t)
		app.width, app.height = size[0], size[1]
		loadSample(app)
		app.tab = TabRank
		app.picker.open = true
		app.picker.cursor = 0

		lines := strings.Split(app.viewContent(), "\n")
		if len(lines) != size[1] {
			t.Fatalf("%dx%d 浮层行数 %d", size[0], size[1], len(lines))
		}
		for i, line := range lines {
			if w := styledWidth(line); w > size[0] {
				t.Fatalf("%dx%d 第 %d 行宽 %d", size[0], size[1], i, w)
			}
		}
	}
}

// TestNowPlayingPageShowsSong 校验播放页展示歌名、状态与歌词。
func TestNowPlayingPageShowsSong(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabSearch
	app.width, app.height = 110, 32

	raw := "[00:00.00]第一句歌词\n[00:05.00]第二句歌词"
	app.now = nowPane{open: true, song: songs[0], raw: raw, timeline: lyricTimeline(raw)}

	out := app.viewContent()
	for _, want := range []string{"正在播放", songs[0].Title(), "歌词", "第一句歌词"} {
		if !strings.Contains(out, want) {
			t.Fatalf("播放页应包含 %q", want)
		}
	}
	if lines := strings.Split(out, "\n"); len(lines) != app.height {
		t.Fatalf("行数 %d，期望 %d", len(lines), app.height)
	}
}

// TestLyricTimelineParsesLRC 校验 LRC 时间戳解析、多时间戳展开与排序。
func TestLyricTimelineParsesLRC(t *testing.T) {
	raw := "[ti:测试]\n[ar:歌手]\n[00:01.00]第一句\n[00:02.50][00:04.00]重复句\n[00:03]无小数\n"
	cues := lyricTimeline(raw)
	if len(cues) != 4 {
		t.Fatalf("应解析出 4 条歌词，实际 %d", len(cues))
	}
	want := []string{"第一句", "重复句", "无小数", "重复句"}
	for i, cue := range cues {
		if cue.text != want[i] {
			t.Fatalf("第 %d 条应为 %q，实际 %q", i, want[i], cue.text)
		}
	}
	if cues[1].at != 2500*time.Millisecond {
		t.Fatalf("毫秒时间戳解析错误: %v", cues[1].at)
	}
	if cues[2].at != 3*time.Second {
		t.Fatalf("整秒时间戳解析错误: %v", cues[2].at)
	}
}

// TestLyricTimelineIgnoresPerCharStamps 校验逐字歌词（每个字一个时间戳）不会被拆成一堆重复行。
func TestLyricTimelineIgnoresPerCharStamps(t *testing.T) {
	raw := "[00:00.00]许[00:00.03]嵩 [00:00.06]- [00:00.09]天[00:00.12]龙[00:00.15]八[00:00.18]部[00:00.21]之[00:00.24]宿[00:00.27]敌[00:00.31]\n" +
		"[00:00.31]作[00:00.51]词：[00:00.67]许[00:00.82]嵩[00:00.92]\n" +
		"[00:00.31]作[00:00.51]曲：[00:00.67]许[00:00.82]嵩[00:00.92]\n" +
		"[00:22.52]会[00:23.02]在[00:23.28]何[00:23.58]处[00:23.94]见[00:24.30]到[00:24.65]你[00:25.73]\n"

	cues := lyricTimeline(raw)
	if len(cues) != 2 {
		t.Fatalf("逐字歌词应只解析出 2 条（制作信息已过滤），实际 %d：%v", len(cues), cues)
	}
	if cues[0].text != "许嵩 - 天龙八部之宿敌" || cues[0].at != 0 {
		t.Fatalf("标题行解析错误：at=%v text=%q", cues[0].at, cues[0].text)
	}
	if cues[1].text != "会在何处见到你" || cues[1].at != 22520*time.Millisecond {
		t.Fatalf("正文行解析错误：%+v", cues[1])
	}

	// 纯文本清洗也要把字间时间戳吃干净，并丢掉制作信息。
	lines := lyricLines(raw)
	if len(lines) != 2 || lines[1] != "会在何处见到你" {
		t.Fatalf("纯文本歌词清洗错误：%v", lines)
	}
}

// TestNowLyricsFollowsPosition 校验歌词按播放进度定位当前行。
func TestNowLyricsFollowsPosition(t *testing.T) {
	app := newTestApp(t)
	raw := "[00:00.00]第一句\n[00:10.00]第二句\n[00:20.00]第三句"
	app.now = nowPane{open: true, timeline: lyricTimeline(raw)}

	texts, active := app.nowLyrics(11 * time.Second)
	if active != 1 || texts[active] != "第二句" {
		t.Fatalf("11s 应停在第二句，实际 active=%d", active)
	}
	if _, active := app.nowLyrics(-time.Second); active != -1 {
		t.Fatalf("开播前不应高亮任何行，实际 %d", active)
	}
}

// TestNowPlayingKeys 校验 v 打开、esc 返回且不退出程序。
func TestNowPlayingKeys(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.tab = TabSearch

	app.handleKey(runeKey('v'))
	if !app.now.open {
		t.Fatal("v 应打开播放页")
	}
	_, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.now.open {
		t.Fatal("esc 应关闭播放页")
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("关闭播放页不应退出程序")
		}
	}
}

// TestNowPlayingFitsTerminal 校验播放页在各尺寸下行数与宽度均合规。
func TestNowPlayingFitsTerminal(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {110, 34}, {80, 24}, {64, 22}, {40, 15}} {
		app := newTestApp(t)
		songs := loadSample(app)
		app.width, app.height = size[0], size[1]

		raw := strings.Repeat("[00:01.00]测试歌词内容稍微长一点用于验证窗口裁剪\n", 40)
		app.now = nowPane{open: true, song: songs[0], raw: raw, timeline: lyricTimeline(raw)}

		lines := strings.Split(app.viewContent(), "\n")
		if len(lines) != size[1] {
			t.Fatalf("%dx%d 播放页行数 %d", size[0], size[1], len(lines))
		}
		for i, line := range lines {
			if w := styledWidth(line); w > size[0] {
				t.Fatalf("%dx%d 第 %d 行宽 %d", size[0], size[1], i, w)
			}
		}
	}
}

// TestPlaybackErrorKeepsStatusBarHint 校验错误原因不占满状态栏、退出提示仍在。
func TestPlaybackErrorKeepsStatusBarHint(t *testing.T) {
	app := newTestApp(t)
	loadSample(app)
	app.setNotice("播放失败: 解析播放地址失败")

	lines := strings.Split(app.viewContent(), "\n")
	last := lines[len(lines)-1]
	if strings.Contains(last, "播放失败") {
		t.Fatalf("状态栏不应重复播放失败原因: %q", last)
	}
	if !strings.Contains(last, "q 退出") {
		t.Fatalf("状态栏应保留退出提示: %q", last)
	}
}

// TestNowPlayingLyricsCentered 校验歌词窗口水平居中、当前行带标记并停在窗口中间。
func TestNowPlayingLyricsCentered(t *testing.T) {
	app := newTestApp(t)
	raw := "[00:00.00]短句\n[00:08.00]第二句歌词内容更长一些\n[00:16.00]第三句"
	app.now = nowPane{open: true, raw: raw, timeline: lyricTimeline(raw)}

	rows := app.nowLyricBody(60, 9, 9*time.Second)
	if len(rows) != 9 {
		t.Fatalf("歌词窗口应有 9 行，实际 %d", len(rows))
	}
	active := -1
	for i, line := range rows {
		if w := styledWidth(line); w != 60 {
			t.Fatalf("第 %d 行宽 %d，期望 60", i, w)
		}
		if strings.Contains(line, "第二句") {
			active = i
		}
	}
	if active != 4 {
		t.Fatalf("当前行应停在窗口中间（第 4 行），实际 %d", active)
	}

	line := rows[active]
	left := len(line) - len(strings.TrimLeft(line, " "))
	right := 60 - left - styledWidth(strings.TrimSpace(line))
	if diff := left - right; diff > 1 || diff < -1 {
		t.Fatalf("当前行未水平居中：左 %d 右 %d", left, right)
	}
}

// TestNowPlayingShowsNextSong 校验播放页展示队列里的下一首。
func TestNowPlayingShowsNextSong(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.queue.Set(songs, 0)

	next, ok := app.queueNext()
	if !ok || next.Title() != songs[1].Title() {
		t.Fatalf("下一首应为 %q，实际 %q", songs[1].Title(), next.Title())
	}
	out := strings.Join(app.nowInfo(songs[0], media.Status{}, 80, 10), "\n")
	if !strings.Contains(out, "下一首") || !strings.Contains(out, songs[1].Title()) {
		t.Fatalf("信息块应展示下一首：%q", out)
	}

	app.queue.Set(songs[:1], 0)
	if _, ok := app.queueNext(); ok {
		t.Fatal("队列只有一首时不应有下一首")
	}
}

// TestNowPlayingShowsSwapHint 校验自动换源后播放页会说明换了什么。
func TestNowPlayingShowsSwapHint(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	swap := "原版本不可播，已自动换到「咪咕音乐」的《天龙八部之宿敌》"

	out := strings.Join(app.nowInfo(songs[0], media.Status{Swap: swap}, 80, 10), "\n")
	if !strings.Contains(out, "换源 ") || !strings.Contains(out, "咪咕音乐") {
		t.Fatalf("信息块应展示换源提示：%q", out)
	}

	// 没有换源时信息块不出现换源行，快捷键统一收在页面底部的条里。
	plain := strings.Join(app.nowInfo(songs[0], media.Status{}, 80, 10), "\n")
	if strings.Contains(plain, "换源") {
		t.Fatalf("未换源时不应展示换源提示：%q", plain)
	}
	if footer := app.nowFooter(80); !strings.Contains(footer, "space 暂停") {
		t.Fatalf("底部快捷键条应展示操作提示：%q", footer)
	}
}

// TestNowProgressFillsWidth 校验进度条整行宽度精确，只画进度填充、不画圆点进度头。
func TestNowProgressFillsWidth(t *testing.T) {
	app := newTestApp(t)
	for _, w := range []int{24, 40, 80} {
		st := media.Status{State: media.StatePlaying, Position: 30 * time.Second, Duration: 120 * time.Second}
		line := app.nowProgress(w, st)
		if got := styledWidth(line); got != w {
			t.Fatalf("宽 %d 的进度条实际 %d", w, got)
		}
		if !strings.Contains(line, "━") {
			t.Fatalf("播放中应有进度填充：%q", line)
		}
		if strings.Contains(line, "●") {
			t.Fatalf("进度条不应再画圆点进度头：%q", line)
		}
	}
	done := app.nowProgress(40, media.Status{Position: 120 * time.Second, Duration: 120 * time.Second})
	if strings.Contains(done, "●") {
		t.Fatalf("播完后不应还有进度头：%q", done)
	}
}

// TestNowPlayingCompactDropsCover 校验窄屏/矮屏下把空间让给进度与歌词。
func TestNowPlayingCompactDropsCover(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.width, app.height = 56, 20
	raw := strings.Repeat("[00:05.00]测试歌词\n", 8)
	app.now = nowPane{open: true, song: songs[0], raw: raw, timeline: lyricTimeline(raw)}

	out := app.viewContent()
	if strings.Contains(out, "KUGOU") {
		t.Fatal("窄屏下不应再放封面")
	}
	for _, want := range []string{songs[0].Title(), "歌词", "测试歌词"} {
		if !strings.Contains(out, want) {
			t.Fatalf("窄屏播放页应包含 %q", want)
		}
	}
}

// lyricSample 生成 n 句带时间戳的歌词，每句间隔一秒。
func lyricSample(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "[00:%02d.00]第 %d 句歌词\n", i, i)
	}
	return b.String()
}

// TestDetailLyricsFollowsPlayback 校验详情页歌词跟着播放进度滚动并高亮当前行。
func TestDetailLyricsFollowsPlayback(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]
	text := lyricSample(40)

	app.width, app.height = 110, 34
	app.detail = detailPane{open: true, song: song, lyrics: text, follow: true}
	app.status = media.Status{
		State: media.StatePlaying, Song: &song,
		Position: 30 * time.Second, Duration: 260 * time.Second,
	}

	_, _, rows := app.detailLayout(app.width-2, app.bodyHeight()-2)
	if rows < 5 {
		t.Fatalf("测试尺寸下歌词区应有足够行数，实际 %d", rows)
	}

	app.syncDetailFollow(app.status)
	if app.detail.scroll == 0 {
		t.Fatal("详情页歌词应随进度滚动，而不是停在开头")
	}
	// 第 30 句（下标 29）应该落在可视窗口内。
	if app.detail.scroll > 29 || app.detail.scroll+rows <= 29 {
		t.Fatalf("当前行不在窗口内：scroll=%d rows=%d", app.detail.scroll, rows)
	}

	out := app.viewDetail(app.width-2, app.bodyHeight()-2)
	if !strings.Contains(out, styleLyricBand.Render(" 第 30 句歌词 ")) {
		t.Fatalf("当前行应带高亮底色：%q", out)
	}
	if !strings.Contains(out, "跟随中") {
		t.Fatalf("应提示正在跟随：%q", out)
	}
}

// TestDetailManualScrollStopsFollow 校验手动滚动后停住，g 重新恢复跟随。
func TestDetailManualScrollStopsFollow(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]

	app.width, app.height = 110, 34
	app.detail = detailPane{open: true, song: song, lyrics: lyricSample(40), follow: true}
	app.status = media.Status{
		State: media.StatePlaying, Song: &song,
		Position: 30 * time.Second, Duration: 260 * time.Second,
	}
	app.syncDetailFollow(app.status)

	app.handleDetailKey("j")
	if app.detail.follow {
		t.Fatal("手动滚动后应停止跟随")
	}
	held := app.detail.scroll
	app.syncDetailFollow(app.status)
	if app.detail.scroll != held {
		t.Fatalf("停止跟随后进度不应再改变：%d -> %d", held, app.detail.scroll)
	}

	app.handleDetailKey("g")
	if !app.detail.follow {
		t.Fatal("g 应恢复跟随")
	}
	if app.detail.scroll == held {
		t.Fatal("g 应立即把当前行重新拉回窗口中间")
	}
}

// TestNowPlayingWideStage 校验宽屏播放页：内容居中、行宽精确、当前行高亮。
func TestNowPlayingWideStage(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]
	text := lyricSample(40)

	// 高度比旧版多留 1 行：播放条与底部快捷键栏之间新增了一行间隔。
	app.width, app.height = 110, 32
	app.now = nowPane{open: true, song: song, raw: text, timeline: lyricTimeline(text)}
	app.status = media.Status{
		State: media.StatePlaying, Song: &song,
		Position: 21 * time.Second, Duration: 260 * time.Second, Volume: 0.5,
	}

	lines := strings.Split(app.viewNowPlaying(app.width, app.bodyHeight()), "\n")
	if len(lines) != app.bodyHeight() {
		t.Fatalf("播放页应有 %d 行，实际 %d", app.bodyHeight(), len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w != app.width {
			t.Fatalf("第 %d 行宽 %d，期望 %d", i, w, app.width)
		}
	}
	if strings.HasPrefix(lines[1], "╭") {
		t.Fatal("宽屏下封面应居中，而不是贴着左边缘")
	}

	out := strings.Join(lines, "\n")
	if !strings.Contains(out, styleLyricBand.Render(" 第 21 句歌词 ")) {
		t.Fatalf("当前行应带高亮底色：%q", out)
	}
	if !strings.Contains(out, "space 暂停") {
		t.Fatalf("页面底部应有快捷键条：%q", out)
	}
}

// TestFramesMatchTerminalHeight 校验各种页面、各种尺寸下渲染出来的帧严格等于终端高宽。
// 帧高多一行会顶掉顶部内容，少一行会把上一帧的播放条留在屏幕上（残影）。
func TestFramesMatchTerminalHeight(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.rank.songs.Set(songs)
	app.detail.song = songs[0]
	app.detail.lyrics = lyricSample(40)
	app.detail.loading = false
	app.now.song = songs[0]
	app.now.raw = lyricSample(40)
	app.lastErr = "下载音频失败: 连接被拒绝"

	states := map[string]func(){
		"搜索":   func() { app.tab = TabSearch },
		"排行":   func() { app.tab = TabRank; app.rank.focus = 1 },
		"历史":   func() { app.tab = TabHistory },
		"收藏":   func() { app.tab = TabFavorites },
		"设置":   func() { app.tab = TabSettings },
		"详情":   func() { app.tab = TabSearch; app.detail.open = true },
		"播放页":  func() { app.detail.open = false; app.now.open = true },
		"帮助":   func() { app.now.open = false; app.showHelp = true },
		"错误":   func() { app.showHelp = false; app.showError = true },
		"选源浮层": func() { app.showError = false; app.picker.open = true },
	}

	for _, size := range [][2]int{{40, 15}, {56, 20}, {80, 24}, {100, 34}, {133, 67}} {
		app.width, app.height = size[0], size[1]
		for name, setup := range states {
			app.picker.open, app.showHelp, app.showError = false, false, false
			app.detail.open, app.now.open = false, false
			setup()

			lines := strings.Split(app.viewContent(), "\n")
			if len(lines) != app.height {
				t.Fatalf("%s @%dx%d 行数 %d，期望 %d", name, size[0], size[1], len(lines), app.height)
			}
			for i, line := range lines {
				if w := styledWidth(line); w > app.width {
					t.Fatalf("%s @%dx%d 第 %d 行宽 %d 超过终端宽", name, size[0], size[1], i+1, w)
				}
			}
		}
	}
}

// TestFavoriteShowsUpInFavoritesTab 校验在别的页面收藏后，切到收藏页能立刻看到那首歌。
func TestFavoriteShowsUpInFavoritesTab(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[0]

	// 模拟在搜索页按 f：异步命令拿到结果后交给 Update 处理。
	if _, cmd := app.Update(app.toggleFavoriteOf(song)()); cmd != nil {
		app.Update(cmd())
	}
	if !app.favorites[song.Key()] {
		t.Fatal("收藏后内存状态应更新")
	}
	if app.favs.list.Len() != 0 {
		t.Fatalf("还没切到收藏页，列表不应自己长出数据（实际 %d 条）", app.favs.list.Len())
	}

	cmd := app.switchTab(TabFavorites)
	if cmd == nil {
		t.Fatal("切到收藏页应触发重新读库")
	}
	app.Update(cmd())

	if app.favs.list.Len() != 1 {
		t.Fatalf("收藏页应有 1 首，实际 %d 首", app.favs.list.Len())
	}
	got, ok := app.favs.list.Selected()
	if !ok || got.Key() != song.Key() {
		t.Fatalf("收藏页首条应为刚收藏的歌，实际 %#v", got)
	}
	if out := app.viewContent(); !strings.Contains(out, song.Title()) {
		t.Fatalf("收藏页应渲染出刚收藏的歌：%q", out)
	}
}

// TestUnfavoriteKeepsListInPlace 校验在收藏页取消收藏时就地移除，光标不跳回顶部。
func TestUnfavoriteKeepsListInPlace(t *testing.T) {
	app := newTestApp(t)
	songs := sampleSongs()
	for _, song := range songs[:2] {
		if _, cmd := app.Update(app.toggleFavoriteOf(song)()); cmd != nil {
			app.Update(cmd())
		}
	}
	if cmd := app.switchTab(TabFavorites); cmd != nil {
		app.Update(cmd())
	}
	if app.favs.list.Len() != 2 {
		t.Fatalf("收藏页应有 2 首，实际 %d 首", app.favs.list.Len())
	}

	// 最近收藏在前，光标停在第二行时取消那一首。
	app.favs.list.MoveTo(1, app.libraryRows())
	victim, _ := app.favs.list.Selected()
	if _, cmd := app.Update(app.toggleFavoriteOf(victim)()); cmd != nil {
		app.Update(cmd())
	}

	if app.favs.list.Len() != 1 {
		t.Fatalf("取消收藏后应只剩 1 首，实际 %d 首", app.favs.list.Len())
	}
	if app.favorites[victim.Key()] {
		t.Fatal("取消收藏后内存状态应清除")
	}
	rest, _ := app.favs.list.Selected()
	if rest.Key() == victim.Key() {
		t.Fatalf("被取消收藏的歌不应还留在列表里: %#v", rest)
	}
	if app.favs.list.cursor != 0 {
		t.Fatalf("光标应落在剩下的那一行，实际 %d", app.favs.list.cursor)
	}
}

// TestSidebarNavIconsAlign 校验侧边栏各导航项的宽度一致，标题落在同一列，
// 且不再使用图标（统一纯文字，避免终端把符号渲染成彩色 emoji）。
func TestSidebarNavIconsAlign(t *testing.T) {
	app := newTestApp(t)
	const w = 20
	for active := range tabTitles {
		app.tab = Tab(active)
		for i := range tabTitles {
			line := app.sidebarNavLine(i, w)
			if got := styledWidth(line); got != w {
				t.Fatalf("tab %d (active %d) 行宽 = %d, 期望 %d", i, active, got, w)
			}
			plain := ansi.Strip(line)
			want := "  " + tabTitles[i]
			if i == active {
				want = "▌ " + tabTitles[i]
			}
			if !strings.HasPrefix(plain, want) {
				t.Fatalf("tab %d (active %d) 前缀 = %q, 期望 %q", i, active, plain, want)
			}
		}
	}
}

// TestSidebarKeyboardFocus 校验左侧导航栏可以用键盘控制：
// 左方向键把焦点移入侧栏，j/k（或上下、tab）切换页面，右/enter/esc 回到内容区。
func TestSidebarKeyboardFocus(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.focus = 0

	if !strings.Contains(app.viewContent(), "1-6 / tab 切页") {
		t.Fatal("侧栏应提示可用 1-6 / tab 切换页面")
	}

	app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if !app.navFocus {
		t.Fatal("推荐页左栏按左方向键应把焦点移入侧栏")
	}
	if !strings.Contains(app.viewContent(), "j/k 切页") {
		t.Fatal("侧栏获得焦点后应显示切换提示")
	}

	app.Update(runeKey('j'))
	if app.tab != TabSearch || !app.navFocus {
		t.Fatalf("侧栏焦点下按 j 应切到搜索页并保持焦点，实际 tab=%v focus=%v", app.tab, app.navFocus)
	}
	app.Update(runeKey('k'))
	if app.tab != TabDiscover || !app.navFocus {
		t.Fatalf("侧栏焦点下按 k 应切回推荐页并保持焦点，实际 tab=%v focus=%v", app.tab, app.navFocus)
	}

	app.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if app.navFocus {
		t.Fatal("按右方向键应退出侧栏焦点")
	}

	// 推荐页在歌单栏按左方向键只左移一栏，不应抢焦点。
	app.discover.focus = 1
	app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if app.navFocus || app.discover.focus != 0 {
		t.Fatalf("歌单栏按左应回到分类栏，实际 focus=%d navFocus=%v", app.discover.focus, app.navFocus)
	}

	// 历史页左方向键进入侧栏，esc 退出焦点而不退出程序。
	app.tab = TabHistory
	app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if !app.navFocus {
		t.Fatal("历史页按左方向键应聚焦侧栏")
	}
	app.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.navFocus {
		t.Fatal("侧栏焦点下按 esc 应退出焦点")
	}

	// 数字键直接跳页，并保持侧栏焦点。
	app.tab = TabDiscover
	app.discover.focus = 0
	app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	app.Update(runeKey('3'))
	if app.tab != TabRank || !app.navFocus {
		t.Fatalf("侧栏焦点下按 3 应跳到排行页并保持焦点，实际 tab=%v focus=%v", app.tab, app.navFocus)
	}

	// 非导航按键先退出焦点再按常规逻辑处理。
	app.Update(runeKey('s'))
	if app.navFocus || !app.picker.open {
		t.Fatalf("侧栏焦点下按 s 应退出焦点并打开来源选择，实际 navFocus=%v picker=%v", app.navFocus, app.picker.open)
	}
}

// TestPlayingSongLoadsCover 校验开始播放/切歌时会为侧边栏「正在播放」拉取封面，且同一首不重复请求。
func TestPlayingSongLoadsCover(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]
	song.Cover = "https://example.com/cover.jpg"
	app.coverDir = t.TempDir()

	cmd := app.syncPlayingCover(media.Status{Song: &song})
	if cmd == nil {
		t.Fatal("播放带封面的歌曲时应发起封面加载")
	}
	if !app.coverTried[song.Key()] {
		t.Fatal("应记录该歌曲的封面请求")
	}
	if again := app.syncPlayingCover(media.Status{Song: &song}); again != nil {
		t.Fatal("同一首歌不应重复请求封面")
	}
	if app.syncPlayingCover(media.Status{}) != nil || app.coverSongKey != "" {
		t.Fatal("没有播放歌曲时应重置封面请求状态")
	}
}

// TestStaleRankSongsIgnored 校验快速切换榜单时，旧榜单迟到的响应不会覆盖当前榜单歌曲。
func TestStaleRankSongsIgnored(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.rank.lists = []model.TopList{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}}
	app.rank.listSel = 1
	app.rank.songs.Set(nil)

	app.onRankSongs(rankSongsMsg{listID: "a", listName: "A", songs: songs})
	if app.rank.songs.Len() != 0 {
		t.Fatalf("过期榜单响应不应覆盖当前列表，实际 %d 首", app.rank.songs.Len())
	}
	app.onRankSongs(rankSongsMsg{listID: "b", listName: "B", songs: songs})
	if app.rank.songs.Len() != len(songs) {
		t.Fatalf("当前榜单响应应生效，实际 %d 首", app.rank.songs.Len())
	}
}

// TestThaiCombiningMarksFitWidth 校验带组合附加符号（泰语等）的行不会超出终端宽度。
// WezTerm / ConPTY 会把这类符号按 1 格绘制，若按零宽计算，整行会超出终端宽度自动换行，
// 把 alt screen 顶乱（表现为列表“跳回顶部”）。
func TestThaiCombiningMarksFitWidth(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabRank
	app.rank.srcIdx = 0
	app.rank.lists = []model.TopList{
		{ID: hotListID, Name: "热门单曲", Source: "kugou", Extra: map[string]string{"group": "热门"}},
		{ID: "thai", Name: "泰语榜", Source: "kugou", TrackCount: 100, Extra: map[string]string{"group": "曲风"}},
	}
	app.rank.listSel = 1
	app.rank.focus = 0
	app.rank.songs.Set([]catalog.Song{
		{
			SourceID: "kugou", SourceName: "酷狗音乐", SourceBadge: "酷狗", Rank: 1,
			Song: model.Song{
				ID: "t1", Name: "Love's Eye View (เพลงประกอบซีรีส์ มีสติหน่อยคุณธีร์ Me and Thee)",
				Artist: "ภูวินทร์ ตั้งศักดิ์ยืน", Duration: 200, Ext: "mp3",
			},
		},
		{
			SourceID: "kugou", SourceName: "酷狗音乐", SourceBadge: "酷狗", Rank: 2,
			Song: model.Song{
				ID: "t2", Name: "เทหมดหน้าตัก (All In)",
				Artist: "ภูวินทร์ ตั้งศักดิ์ยืน", Duration: 175, Ext: "mp3",
			},
		},
	})
	for _, w := range []int{110, 96, 84} {
		app.width = w
		out := app.viewContent()
		for i, line := range strings.Split(out, "\n") {
			if got := styledWidth(line); got > w {
				t.Fatalf("宽 %d 第 %d 行宽度 %d 超出终端: %q", w, i, got, ansi.Strip(line))
			}
		}
	}
	// 截断与补齐都按“组合符号占 1 格”计算。
	title := "Love's Eye View (เพลงประกอบซีรีส์ มีสติหน่อยคุณธีร์ Me and Thee)"
	if got := textWidth(truncate(title, 20)); got > 20 {
		t.Fatalf("truncate 后宽度应不超过 20，实际 %d", got)
	}
	if got := textWidth(padRight(title, 30)); got != 30 {
		t.Fatalf("padRight 后宽度应为 30，实际 %d", got)
	}
}

// TestJumpKeysLoadSelectedChart 校验 g / G 跳到首尾榜单后会真正发起歌曲加载。
func TestJumpKeysLoadSelectedChart(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabRank
	app.rank.focus = 0
	app.rank.lists = []model.TopList{
		{ID: hotListID, Name: "热门单曲", Source: "kugou"},
		{ID: "b", Name: "B", Source: "kugou"},
	}
	app.rank.listSel = 1
	if cmd := app.jumpTop(); cmd == nil {
		t.Fatal("g 跳到顶部榜单后应返回加载命令")
	}
	if app.rank.listSel != 0 {
		t.Fatalf("g 应选中第一个榜单，实际 %d", app.rank.listSel)
	}
	if cmd := app.jumpBottom(); cmd == nil {
		t.Fatal("G 跳到底部榜单后应返回加载命令")
	}
	if app.rank.listSel != 1 {
		t.Fatalf("G 应选中最后一个榜单，实际 %d", app.rank.listSel)
	}
}

// TestListKeyRepeatDropped 校验按住方向键产生的自动连发会被丢弃（按住只走一步，
// 不会一路滑过多个榜单），而人手快速连按不受影响。
func TestListKeyRepeatDropped(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabHistory
	// 用多份歌曲保证列表足够长，能区分多次移动。
	app.history.list.Set(append(append([]catalog.Song{}, songs...), songs...))

	now := time.Unix(1000, 0)
	app.timeNow = func() time.Time { return now }

	down := tea.KeyPressMsg{Code: tea.KeyDown}
	// 第一次按下：立即下移一行。
	app.Update(down)
	if got := app.history.list.cursor; got != 1 {
		t.Fatalf("第一次按 ↓ 应下移一行，实际 %d", got)
	}
	// 模拟系统自动连发：每 30ms 一次，持续约 1 秒，全部应被丢弃，按住只走一步。
	for i := 0; i < 30; i++ {
		now = now.Add(30 * time.Millisecond)
		app.Update(down)
	}
	if got := app.history.list.cursor; got != 1 {
		t.Fatalf("按住连发应被丢弃，按住 1 秒后仍应停在第 1 行，实际 %d", got)
	}
	// 松手后再次按下（间隔 150ms）：应正常下移一行。
	now = now.Add(150 * time.Millisecond)
	app.Update(down)
	if got := app.history.list.cursor; got != 2 {
		t.Fatalf("松手后再次按 ↓ 应下移一行，实际 %d", got)
	}
	// 人手快速连按（间隔 120ms）：每次都应生效，不能丢按。
	for want := 3; want <= 5; want++ {
		now = now.Add(120 * time.Millisecond)
		app.Update(down)
		if got := app.history.list.cursor; got != want {
			t.Fatalf("人手快速连按应生效，期望第 %d 行，实际 %d", want, got)
		}
	}
	// 切换方向键不是同键连发，应立即生效。
	now = now.Add(20 * time.Millisecond)
	app.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if got := app.history.list.cursor; got != 4 {
		t.Fatalf("切换方向键应生效，期望第 4 行，实际 %d", got)
	}
}

// TestWheelRepeatThrottled 校验滚轮快速连续滚动会被限速，而正常单次滚动不受影响。
func TestWheelRepeatThrottled(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabHistory
	var many []catalog.Song
	for i := 0; i < 4; i++ {
		many = append(many, songs...)
	}
	app.history.list.Set(many)

	now := time.Unix(2000, 0)
	app.timeNow = func() time.Time { return now }

	wheelDown := tea.MouseWheelMsg{Button: tea.MouseWheelDown}
	app.handleMouse(wheelDown)
	if got := app.history.list.cursor; got != 3 {
		t.Fatalf("滚轮下滚一次应下移 3 行，实际 %d", got)
	}
	// 30ms 一次的连续滚动应被限速丢弃。
	for i := 0; i < 5; i++ {
		now = now.Add(30 * time.Millisecond)
		app.handleMouse(wheelDown)
	}
	if got := app.history.list.cursor; got != 3 {
		t.Fatalf("滚轮连发应被限速，实际 %d", got)
	}
	// 超过限速间隔后再滚动应生效。
	now = now.Add(keyWheelEvery)
	app.handleMouse(wheelDown)
	if got := app.history.list.cursor; got != 6 {
		t.Fatalf("间隔足够后滚轮应生效，期望第 6 行，实际 %d", got)
	}
}

// TestStatusHintFollowsOverlayPage 校验二级页/浮层的状态栏提示不会沿用底下的标签页。
func TestStatusHintFollowsOverlayPage(t *testing.T) {
	app := newTestApp(t)
	app.width = 110
	app.tab = TabDiscover
	app.detail.open = true
	if got := app.statusHint(); !strings.Contains(got, "滚动歌词") {
		t.Fatalf("详情页状态栏应显示歌词操作提示，实际 %q", got)
	}
	app.detail.open = false
	app.picker.open = true
	if got := app.statusHint(); !strings.Contains(got, "选择来源") {
		t.Fatalf("来源选择器状态栏应显示选择提示，实际 %q", got)
	}
	app.picker.open = false
	app.showHelp = true
	if got := app.statusHint(); !strings.Contains(got, "关闭帮助") {
		t.Fatalf("帮助页状态栏应显示关闭提示，实际 %q", got)
	}
}

// TestIdlePlayerBarHasNoDuplicateHints 校验空闲播放条只保留状态与音量，不再重复状态栏快捷键。
func TestIdlePlayerBarHasNoDuplicateHints(t *testing.T) {
	app := newTestApp(t)
	app.width = 110
	lines := strings.Split(app.viewPlayerBar(), "\n")
	if len(lines) != 2 {
		t.Fatalf("播放条应有两行，实际 %d", len(lines))
	}
	if strings.Contains(lines[1], "播放页") || strings.Contains(lines[1], "排行榜") {
		t.Fatalf("空闲播放条不应重复快捷键提示: %q", lines[1])
	}
	if !strings.Contains(lines[1], "未在播放") || !strings.Contains(lines[1], "%") {
		t.Fatalf("空闲播放条应显示状态与音量: %q", lines[1])
	}
}

// TestPlayerBarTransportGlyphsAreText 校验播放条与界面不再使用会被渲染成彩色 emoji 的符号图标。
func TestPlayerBarTransportGlyphsAreText(t *testing.T) {
	app := newTestApp(t)
	app.width = 110
	songs := loadSample(app)
	app.status = media.Status{
		State:    media.StatePlaying,
		Song:     &songs[0],
		Position: 30 * time.Second,
		Duration: 269 * time.Second,
		Volume:   0.7,
	}
	bar := app.viewPlayerBar()
	for _, bad := range []string{"⏮", "⏸", "⏯", "⏭", "▶", "◀", "❚", "■", "♪", "♫", "♥", "◆", "★"} {
		if strings.Contains(bar, bad) {
			t.Fatalf("播放条不应使用符号图标 %q: %q", bad, bar)
		}
	}
	for _, want := range []string{"<<", "||", ">>"} {
		if !strings.Contains(bar, want) {
			t.Fatalf("播放条应包含文本控制符 %q: %q", want, bar)
		}
	}
}
