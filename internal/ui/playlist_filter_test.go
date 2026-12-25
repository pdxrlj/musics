package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
	"music_demo/internal/store"
)

func keyPressEsc() tea.KeyPressMsg       { return tea.KeyPressMsg{Code: tea.KeyEsc} }
func keyPressEnter() tea.KeyPressMsg     { return tea.KeyPressMsg{Code: tea.KeyEnter} }
func keyPressBackspace() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyBackspace} }

func sampleDiscoverPlaylists() []model.Playlist {
	return []model.Playlist{
		{Source: "soda", ID: "a", Name: "深夜 emo 精选", Creator: "小夜", Description: "适合一个人听"},
		{Source: "soda", ID: "b", Name: "通勤电子", Creator: "DJ 阿泽", Description: "路上提神"},
		{Source: "soda", ID: "c", Name: "华语经典", Creator: "电台", Description: "怀旧金曲"},
	}
}

func playlistNames(pls []model.Playlist) string {
	names := make([]string, 0, len(pls))
	for _, pl := range pls {
		names = append(names, pl.Name)
	}
	return strings.Join(names, "|")
}

func TestPlaylistFilterAndSelection(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.focus = 1
	app.discover.allPlaylists = sampleDiscoverPlaylists()
	app.rebuildDiscoverPlaylists("")
	// 模拟首屏已加载第一条歌单的歌曲（onDiscoverPlaylists 的正常状态）。
	app.discover.songsFor, app.discover.songsSrc = "a", "soda"
	app.viewContent()

	if got := playlistNames(app.discover.playlists); got != "深夜 emo 精选|通勤电子|华语经典" {
		t.Fatalf("初始歌单顺序异常: %s", got)
	}
	if !strings.Contains(ansi.Strip(app.viewContent()), "3 个") {
		t.Fatalf("歌单栏应显示总数：\n%s", ansi.Strip(app.viewContent()))
	}

	// 歌单栏按 / 进入过滤输入，而不是跳到搜索页。
	app.Update(runeKey('/'))
	if !app.plFilterFocus {
		t.Fatalf("按 / 应聚焦歌单过滤框: focus=%v", app.plFilterFocus)
	}
	if app.tab != TabDiscover {
		t.Fatal("歌单过滤不应切到搜索页")
	}
	if hint := ansi.Strip(app.statusHint()); !strings.Contains(hint, "过滤歌单") {
		t.Fatalf("过滤聚焦时状态栏应提示输入，实际 %q", hint)
	}
	view := ansi.Strip(app.viewContent())
	if !strings.Contains(view, "过滤歌单…") {
		t.Fatalf("聚焦时应在歌单栏标题右侧显示输入框：\n%s", view)
	}

	// 输入忽略大小写，空格分词全部命中才算匹配。
	app.Update(runeKey('e'))
	app.Update(runeKey('m'))
	app.Update(runeKey('o'))
	if got := playlistNames(app.discover.playlists); got != "深夜 emo 精选" {
		t.Fatalf("输入 emo 后应只剩深夜歌单，实际 %s", got)
	}
	if q := app.plFilterInput.Value(); q != "emo" {
		t.Fatalf("输入框内容应为 emo，实际 %q", q)
	}
	// 继续输入一个空格和小夜：emo 与小夜同时命中。
	app.Update(runeKey(' '))
	app.Update(runeKey('小'))
	app.Update(runeKey('夜'))
	if got := playlistNames(app.discover.playlists); got != "深夜 emo 精选" {
		t.Fatalf("多关键词应同时命中，实际 %s", got)
	}
	app.Update(runeKey('x'))
	if len(app.discover.playlists) != 0 {
		t.Fatalf("无匹配时应为空，实际 %v", playlistNames(app.discover.playlists))
	}
	emptyView := ansi.Strip(app.viewContent())
	if !strings.Contains(emptyView, "没有匹配") || !strings.Contains(emptyView, "esc") {
		t.Fatalf("无匹配时应给出提示：\n%s", emptyView)
	}
	// 退格删除 x，再删掉「小夜」和多余空格回到 emo。
	for i := 0; i < 3; i++ {
		app.Update(keyPressBackspace())
	}
	if got := playlistNames(app.discover.playlists); got != "深夜 emo 精选" {
		t.Fatalf("退格后应恢复匹配，实际 %s", got)
	}
	// esc：有过滤词先清空并退出输入，恢复完整列表。
	if _, cmd := app.Update(keyPressEsc()); cmd != nil {
		t.Fatal("清空过滤不应产生命令")
	}
	if app.plFilterFocus || app.plFilterInput.Value() != "" {
		t.Fatalf("esc 应清空并退出过滤: focus=%v value=%q", app.plFilterFocus, app.plFilterInput.Value())
	}
	if got := playlistNames(app.discover.playlists); got != "深夜 emo 精选|通勤电子|华语经典" {
		t.Fatalf("清空过滤后应恢复全部歌单，实际 %s", got)
	}
	if !strings.Contains(ansi.Strip(app.statusHint()), "收藏置顶") {
		t.Fatalf("歌单栏状态栏应提示 f 收藏置顶，实际 %q", ansi.Strip(app.statusHint()))
	}

	// 过滤后按 enter：退出输入，并把选中歌单的歌曲加载设到队列（来源取歌单自身来源）。
	app.openPlaylistFilter()
	app.Update(runeKey('通'))
	app.Update(runeKey('勤'))
	app.Update(runeKey('b')) // 不匹配任何歌单
	if len(app.discover.playlists) != 0 {
		t.Fatalf("通勤b 不应匹配，实际 %s", playlistNames(app.discover.playlists))
	}
	app.Update(keyPressBackspace())
	if got := playlistNames(app.discover.playlists); got != "通勤电子" {
		t.Fatalf("通勤 应匹配一条，实际 %s", got)
	}
	if _, cmd := app.Update(keyPressEnter()); cmd == nil {
		t.Fatal("回车加载选中歌单歌曲应返回命令")
	}
	if app.plFilterFocus {
		t.Fatal("回车后应退出过滤输入")
	}
	if app.discover.songsFor != "b" || app.discover.songsSrc != "soda" || !app.discover.songsLoading {
		t.Fatalf("回车应按歌单来源加载歌曲: for=%q src=%q loading=%v",
			app.discover.songsFor, app.discover.songsSrc, app.discover.songsLoading)
	}
	// 过滤词保留，列表仍只显示匹配项。
	if got := playlistNames(app.discover.playlists); got != "通勤电子" {
		t.Fatalf("回车后过滤结果应保留，实际 %s", got)
	}
	// 退出输入后标题仍显示筛选词与条数。
	kept := ansi.Strip(app.viewContent())
	if !strings.Contains(kept, "筛选:通勤") || !strings.Contains(kept, "筛选:通勤 1") {
		t.Fatalf("退出输入后标题应显示筛选词与数量：\n%s", kept)
	}
	// 再次聚焦后 esc 清空过滤词并恢复完整列表。
	app.openPlaylistFilter()
	app.Update(keyPressEsc())
	if app.plFilterFocus || app.plFilterInput.Value() != "" || len(app.discover.playlists) != 3 {
		t.Fatalf("esc 应清空过滤词并恢复列表: focus=%v %q %s", app.plFilterFocus, app.plFilterInput.Value(), playlistNames(app.discover.playlists))
	}
}

func TestPlaylistFavoritePinsAndPersists(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.focus = 1
	app.discover.allPlaylists = sampleDiscoverPlaylists()
	app.rebuildDiscoverPlaylists("")
	app.discover.plSel = 2

	// f 在歌单栏收藏并置顶当前歌单（不是收藏歌曲）。
	if _, cmd := app.Update(runeKey('f')); cmd == nil || !app.discover.songsLoading {
		// 选中项从索引 2 移动到置顶后的索引 0，且它的歌曲尚未加载：触发加载。
		t.Fatalf("收藏置顶后应加载新选中的歌单歌曲: %+v", app.discover)
	}
	if got := playlistNames(app.discover.playlists); got != "华语经典|深夜 emo 精选|通勤电子" {
		t.Fatalf("收藏的歌单应置顶，实际 %s", got)
	}
	if app.discover.plSel != 0 {
		t.Fatalf("置顶后选中项应跟随该歌单，实际 %d", app.discover.plSel)
	}
	if len(app.playlistFavs) != 1 || app.playlistFavs[0].ID != "c" {
		t.Fatalf("收藏列表异常: %+v", app.playlistFavs)
	}
	if !app.playlistFavSet[playlistFavKey(model.Playlist{Source: "soda", ID: "c"})] {
		t.Fatal("收藏集合应包含刚收藏的歌单")
	}
	if app.discover.songsFor != "c" || app.discover.songsSrc != "soda" {
		t.Fatalf("应加载置顶歌单的歌曲: for=%q src=%q", app.discover.songsFor, app.discover.songsSrc)
	}
	if !strings.Contains(app.noticeText, "已收藏并置顶") {
		t.Fatalf("收藏后应提示置顶，实际 %q", app.noticeText)
	}
	if !strings.Contains(ansi.Strip(app.viewContent()), "★ 华语经典") {
		t.Fatalf("歌单卡片应显示收藏星标：\n%s", ansi.Strip(app.viewContent()))
	}
	// 歌曲页也显示收藏歌单名带星标。
	if app.tab != TabDiscover || app.discover.focus != 1 {
		t.Fatal("收藏置顶不应切走标签页或焦点")
	}
	// 持久化：本地存储里已有该歌单。
	if favs, err := app.store.PlaylistFavorites(); err != nil || len(favs) != 1 || favs[0].ID != "c" {
		t.Fatalf("本地存储应保存收藏歌单: %v %+v", err, favs)
	}

	// 模拟切到另一个分类 / 来源：收藏的歌单跨分类全局置顶。
	other := []model.Playlist{
		{Source: "netease", ID: "n1", Name: "新分类歌单", Creator: "官方"},
		{Source: "netease", ID: "n2", Name: "另一个歌单", Creator: "官方"},
	}
	app.discover.allPlaylists = other
	app.rebuildDiscoverPlaylists("")
	if got := playlistNames(app.discover.playlists); got != "华语经典|新分类歌单|另一个歌单" {
		t.Fatalf("跨分类收藏应整体置顶且不与当前列表重复，实际 %s", got)
	}
	// 过滤词按歌单名/作者/简介匹配，置顶收藏也参与过滤；无匹配时收藏暂时隐藏。
	app.plFilterInput.SetValue("官方")
	app.rebuildDiscoverPlaylists("")
	if got := playlistNames(app.discover.playlists); got != "新分类歌单|另一个歌单" {
		t.Fatalf("过滤时置顶收藏不匹配应隐藏，实际 %s", got)
	}
	app.plFilterInput.SetValue("怀旧")
	app.rebuildDiscoverPlaylists("")
	if got := playlistNames(app.discover.playlists); got != "华语经典" {
		t.Fatalf("简介关键词应命中置顶收藏，实际 %s", got)
	}
	app.plFilterInput.SetValue("")
	app.rebuildDiscoverPlaylists("")

	// 在第二首歌单上再收藏一个：最近收藏排最前，且旧收藏依次后移。
	app.discover.plSel = 2 // 另一个歌单
	_ = app.togglePlaylistFavoriteCmd()
	if got := playlistNames(app.playlistFavs); got != "另一个歌单|华语经典" {
		t.Fatalf("最近收藏应排最前，实际 %s", got)
	}
	if got := playlistNames(app.discover.playlists); got != "另一个歌单|华语经典|新分类歌单" {
		t.Fatalf("多个收藏应按最近收藏在前置顶，实际 %s", got)
	}

	// 取消置顶第一个收藏：从列表和置顶区移除；选中项移到了下一个歌单（收藏华语经典）。
	app.discover.plSel = 0
	_ = app.togglePlaylistFavoriteCmd()
	if got := playlistNames(app.playlistFavs); got != "华语经典" {
		t.Fatalf("取消收藏后置顶区应只剩另一条，实际 %s", got)
	}
	if got := playlistNames(app.discover.playlists); got != "华语经典|新分类歌单|另一个歌单" {
		t.Fatalf("取消置顶后该歌单应回到分类原位置，实际 %s", got)
	}
	if !strings.Contains(app.noticeText, "已取消收藏") {
		t.Fatalf("取消收藏应提示，实际 %q", app.noticeText)
	}
	// 当前列表里仍保留的收藏（华语经典）不再被置顶：取消后回到分类原位置并切换歌曲。
	app.discover.allPlaylists = append([]model.Playlist{{Source: "netease", ID: "z0", Name: "首项", Creator: "官方"}}, other...)
	app.rebuildDiscoverPlaylists("")
	if got := playlistNames(app.discover.playlists); got != "华语经典|首项|新分类歌单|另一个歌单" {
		t.Fatalf("置顶顺序异常: %s", got)
	}
	app.discover.plSel = 0
	app.discover.songsFor = "c"
	app.discover.songsSrc = "netease"
	app.discover.songsLoading = false
	cmd := app.togglePlaylistFavoriteCmd()
	if cmd == nil || app.discover.songsFor != "z0" || app.discover.songsSrc != "netease" {
		t.Fatalf("取消后选中项变化应触发加载新选中歌单: cmdNil=%v for=%q src=%q",
			cmd == nil, app.discover.songsFor, app.discover.songsSrc)
	}
	if got := playlistNames(app.discover.playlists); got != "首项|新分类歌单|另一个歌单" {
		t.Fatalf("列表内取消置顶应回到分类顺序，实际 %s", got)
	}
	if len(app.playlistFavs) != 0 || len(app.playlistFavSet) != 0 {
		t.Fatalf("全部取消后收藏应为空: %+v %v", app.playlistFavs, app.playlistFavSet)
	}
	if favs, err := app.store.PlaylistFavorites(); err != nil || len(favs) != 0 {
		t.Fatalf("全部取消后本地存储也应为空: %v %+v", err, favs)
	}

	// 重启后收藏仍然置顶。
	app.discover.plSel = 1
	_ = app.togglePlaylistFavoriteCmd()
	if len(app.playlistFavs) != 1 {
		t.Fatalf("应重新收藏一条，实际 %+v", app.playlistFavs)
	}
	saved := app.playlistFavs[0]
	reopened := New(catalog.New(), app.store, media.NewPlayer(catalog.New(), nil, 0.5))
	reopened.width, reopened.height = 110, 34
	if len(reopened.playlistFavs) != 1 || reopened.playlistFavs[0].Name != saved.Name ||
		!reopened.playlistFavSet[store.PlaylistKey(saved)] {
		t.Fatalf("重启后应恢复收藏歌单: %+v set=%v", reopened.playlistFavs, reopened.playlistFavSet)
	}
	reopened.discover.allPlaylists = sampleDiscoverPlaylists()
	reopened.rebuildDiscoverPlaylists("")
	wantNames := saved.Name + "|深夜 emo 精选|通勤电子|华语经典"
	if got := playlistNames(reopened.discover.playlists); got != wantNames {
		t.Fatalf("重启后歌单栏应把收藏置顶去重，实际 %s", got)
	}
	if n := len(reopened.discover.playlists); n != len(sampleDiscoverPlaylists())+1 {
		t.Fatalf("置顶去重后数量应为 %d，实际 %d", len(sampleDiscoverPlaylists())+1, n)
	}
}

func TestPlaylistFilterClearedOnCategoryReload(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.focus = 1
	app.discover.cats = []model.PlaylistCategory{{ID: "0", Name: "分类"}}
	app.discover.allPlaylists = sampleDiscoverPlaylists()
	app.rebuildDiscoverPlaylists("")
	app.openPlaylistFilter()
	app.plFilterInput.SetValue("通勤")
	app.applyPlaylistFilter()
	if len(app.discover.playlists) != 1 || app.plFilterFocus == false {
		t.Fatalf("过滤应生效: %v focus=%v", playlistNames(app.discover.playlists), app.plFilterFocus)
	}
	// 重新载入分类歌单会清空过滤词、退出聚焦并丢弃旧列表。
	_ = app.loadDiscoverPlaylistsCmd()
	if app.plFilterFocus || app.plFilterInput.Value() != "" || app.discover.allPlaylists != nil || len(app.discover.playlists) != 0 {
		t.Fatalf("重载分类后应清空过滤与旧列表: focus=%v value=%q all=%v shown=%v",
			app.plFilterFocus, app.plFilterInput.Value(), app.discover.allPlaylists, app.discover.playlists)
	}

	// 到达新分类歌单后先重建展示列表，无收藏时与原始顺序一致。
	app.Update(discoverPlaylistsMsg{sourceID: "soda", catID: "0", catName: "分类", playlists: sampleDiscoverPlaylists()})
	if got := playlistNames(app.discover.playlists); got != "深夜 emo 精选|通勤电子|华语经典" {
		t.Fatalf("新分类歌单顺序异常: %s", got)
	}
	if len(app.discover.allPlaylists) != 3 {
		t.Fatalf("原始分类歌单应保存，实际 %d", len(app.discover.allPlaylists))
	}
}

// 兼容旧测试直接构造 discover.playlists / songsFor 的写法：songsSrc 为空时只比较歌单 ID。
func TestDiscoverSongsLoadedForLegacyState(t *testing.T) {
	app := newTestApp(t)
	app.discover.playlists = []model.Playlist{{Source: "kugou", ID: "pl1", Name: "新歌单"}}
	app.discover.songsFor = "pl1"
	if !app.discoverSongsLoadedFor(app.discover.playlists[0]) {
		t.Fatal("songsSrc 为空时应只看歌单 ID")
	}
	app.discover.songsSrc = "netease"
	if app.discoverSongsLoadedFor(app.discover.playlists[0]) {
		t.Fatal("同 ID 不同来源不应视为已加载")
	}
	app.discover.songsSrc = "kugou"
	if !app.discoverSongsLoadedFor(app.discover.playlists[0]) {
		t.Fatal("同 ID 同来源应视为已加载")
	}
}

// TestPlaylistCardsAreRoundedCapsules 校验歌单卡片是周围一圈淡色实线的圆角胶囊：
// 上下边框 + 3 行内容，卡片之间不再插入空白行（上下边框紧邻成一半的视觉间隙）。
func TestPlaylistCardsAreRoundedCapsules(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.focus = 1
	app.discover.allPlaylists = sampleDiscoverPlaylists()
	app.rebuildDiscoverPlaylists("")
	avail := app.mainHeight() - 3
	slot := discoverCardH
	if app.discoverCardRows() != maxInt(avail/slot, 1) {
		t.Fatalf("歌单显示数量应按 %d 行一张计算，实际 %d", slot, app.discoverCardRows())
	}

	out := app.renderDiscoverPlaylists(0, 30, avail)
	if len(out) != avail {
		t.Fatalf("歌单栏高度应填满 %d 行，实际 %d", avail, len(out))
	}
	plain := make([]string, len(out))
	for i, line := range out {
		plain[i] = ansi.Strip(line)
		if w := styledWidth(line); w > 30 {
			t.Fatalf("第 %d 行宽度不应超过 30，实际 %d: %q", i, w, line)
		}
	}
	topBorder := "╭" + strings.Repeat("─", 28) + "╮"
	botBorder := "╰" + strings.Repeat("─", 28) + "╯"
	wantNames := []string{"深夜 emo 精选", "通勤电子", "华语经典"}
	for i, name := range wantNames {
		start := i * slot
		if start+discoverCardH > len(plain) {
			t.Fatalf("第 %d 张卡片应出现在可见区，start=%d", i+1, start)
		}
		if plain[start] != topBorder || plain[start+4] != botBorder {
			t.Fatalf("第 %d 张歌单应有圆角胶囊上下边框: top=%q bottom=%q", i+1, plain[start], plain[start+4])
		}
		for row := start + 1; row <= start+3; row++ {
			if !strings.HasPrefix(plain[row], "│") || !strings.HasSuffix(plain[row], "│") {
				t.Fatalf("胶囊第 %d 行两侧应有实线边框: %q", row-start, plain[row])
			}
			if styledWidth(plain[row]) != 30 {
				t.Fatalf("胶囊内容行宽度应为 30，实际 %d: %q", styledWidth(plain[row]), plain[row])
			}
		}
		if !strings.Contains(plain[start+1], name) {
			t.Fatalf("胶囊内应显示歌单名 %q: %q", name, plain[start+1])
		}
		if i+1 < len(wantNames) {
			// 下一行就是下一张胶囊的顶部边框：中间不再有空白分隔行。
			if !strings.HasPrefix(plain[start+discoverCardH], "╭") {
				t.Fatalf("第 %d 张胶囊应紧接上一张，实际下一行 %q", i+2, plain[start+discoverCardH])
			}
		}
	}
	if strings.Contains(strings.Join(plain[:3*slot], "\n"), "···") {
		t.Fatalf("不应再出现旧的点线分隔：\n%s", strings.Join(plain[:3*slot], "\n"))
	}
	// 选中卡片的边框样式与未选中卡片不同（强调色 / 高亮边框）。
	if out[0] == out[slot] {
		t.Fatal("选中与未选中卡片的边框样式应不同")
	}

	// 鼠标交互：卡片间没有空白行，点下一张卡片的顶部边框或本体都会选中它。
	app.viewContent()
	g := app.discoverGeom
	if g.plCardH != slot {
		t.Fatalf("歌单点击槽位应为 %d 行，实际 %d", slot, g.plCardH)
	}
	if g.plN < 2 {
		t.Fatalf("应至少显示 2 张胶囊卡片，实际 %d", g.plN)
	}
	if _, cmd := app.handleDiscoverMouse(g.plX0+2, g.plY0+slot+1); cmd == nil {
		t.Fatal("点第二张胶囊卡片应返回加载歌曲命令")
	}
	if app.discover.plSel != 1 {
		t.Fatalf("点第二张胶囊卡片应选中索引 1，实际 %d", app.discover.plSel)
	}
}

// TestPlaylistCapsulesHaveNoGapAtAllSizes 校验不同窗口尺寸下胶囊之间都不再出现空白行，
// 并且每张卡片完整保留圆角实线边框。
func TestPlaylistCapsulesHaveNoGapAtAllSizes(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {110, 34}, {100, 30}, {100, 18}, {80, 24}} {
		app := newTestApp(t)
		app.width, app.height = size[0], size[1]
		app.tab = TabDiscover
		app.discover.focus = 1
		app.discover.allPlaylists = sampleDiscoverPlaylists()
		app.rebuildDiscoverPlaylists("")
		out := app.renderDiscoverPlaylists(0, 30, app.mainHeight()-3)
		if len(out) < discoverCardH*2 {
			continue // 极矮窗口只能显示一张卡片
		}
		if plain := ansi.Strip(out[0]); !strings.HasPrefix(plain, "╭") || !strings.HasSuffix(plain, "╮") {
			t.Fatalf("%dx%d 胶囊第一张应有完整圆角上边框: %q", size[0], size[1], plain)
		}
		if plain := ansi.Strip(out[discoverCardH]); !strings.HasPrefix(plain, "╭") || !strings.HasSuffix(plain, "╮") {
			t.Fatalf("%dx%d 第二张胶囊应紧接第一张、中间无空白行: %q", size[0], size[1], plain)
		}
	}
}
