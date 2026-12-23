package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
)

// TestSearchSuggestionPanelShowsHistoryAndHot 校验搜索页空输入时同时展示历史与热门推荐。
func TestSearchSuggestionPanelShowsHistoryAndHot(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.history = []string{"周杰伦", "晴天"}
	app.search.hotWords = []string{"稻香", "晴天"} // 晴天重复，应合并为历史
	app.search.hotLabel = "酷狗音乐"
	app.search.keyword = ""

	out := app.viewContent()
	for _, want := range []string{"搜索建议", "周杰伦", "晴天", "稻香", "历史", "热门", "3 条"} {
		if !strings.Contains(out, want) {
			t.Fatalf("搜索建议面板缺少 %q:\n%s", want, out)
		}
	}
	lines := strings.Split(out, "\n")
	if len(lines) != app.height {
		t.Fatalf("行数应为 %d，实际 %d", app.height, len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w > app.width {
			t.Fatalf("第 %d 行宽度 %d 超过 %d", i+1, w, app.width)
		}
	}
}

// TestSearchSuggestionsFitSmallTerminals 校验不同窗口尺寸下建议面板不会越界。
func TestSearchSuggestionsFitSmallTerminals(t *testing.T) {
	for _, size := range [][2]int{{120, 36}, {80, 24}, {64, 22}, {50, 18}, {40, 15}} {
		app := newTestApp(t)
		app.width, app.height = size[0], size[1]
		app.tab = TabSearch
		app.search.history = []string{"周杰伦", "一个非常非常长的搜索历史关键词用来测试截断效果"}
		app.search.hotWords = []string{"稻香", "七里香"}
		app.search.keyword = ""

		lines := strings.Split(app.viewContent(), "\n")
		if len(lines) != app.height {
			t.Fatalf("%dx%d 行数应为 %d，实际 %d", size[0], size[1], app.height, len(lines))
		}
		for i, line := range lines {
			if w := styledWidth(line); w > app.width {
				t.Fatalf("%dx%d 第 %d 行宽度 %d 超过 %d：%q", size[0], size[1], i+1, w, app.width, line)
			}
		}
	}
}

// TestSearchSuggestionFilterWhileTyping 校验输入时只在本地过滤历史与热门推荐词。
func TestSearchSuggestionFilterWhileTyping(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.history = []string{"周杰伦", "晴天"}
	app.search.hotWords = []string{"稻香", "周深"}
	app.search.focus = true
	app.search.input.SetValue("周")

	out := app.viewContent()
	if !strings.Contains(out, "搜索建议") || !strings.Contains(out, "周杰伦") || !strings.Contains(out, "周深") {
		t.Fatalf("输入时应展示匹配的建议:\n%s", out)
	}
	if strings.Contains(out, "稻香") {
		t.Fatal("不匹配的建议词不应出现")
	}

	app.search.input.SetValue("不存在")
	out = app.viewContent()
	if strings.Contains(out, "搜索建议") {
		t.Fatal("没有匹配建议时不应展示建议面板")
	}
}

// TestSearchSuggestionKeyboardActions 校验建议列表的键盘选择、回车搜索、删除历史与清空。
func TestSearchSuggestionKeyboardActions(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.history = []string{"晴天", "周杰伦"}
	app.search.hotWords = []string{"稻香"}
	app.search.keyword = ""
	app.search.focus = false

	// j 移动到第二条历史，回车按它搜索。
	app.moveCursor(1)
	if app.search.suggestSel != 1 {
		t.Fatalf("下移后选中项应为 1，实际 %d", app.search.suggestSel)
	}
	cmd := app.enterPressed()
	if cmd == nil {
		t.Fatal("回车应触发搜索")
	}
	if app.search.keyword != "周杰伦" || app.search.input.Value() != "周杰伦" {
		t.Fatalf("应按选中的历史词搜索，keyword=%q input=%q", app.search.keyword, app.search.input.Value())
	}
	if app.search.history[0] != "周杰伦" {
		t.Fatalf("搜索后历史应把关键词移到最前: %v", app.search.history)
	}

	// 选中热门推荐词按 d：不能删除。
	app.search.keyword = ""
	app.search.history = []string{"晴天"}
	app.search.hotWords = []string{"稻香"}
	app.search.suggestSel = 1
	app.deleteCmd()
	if !strings.Contains(app.noticeText, "热门推荐词不能删除") {
		t.Fatalf("删除热门词应有提示，实际 %q", app.noticeText)
	}
	if len(app.search.history) != 1 || len(app.search.hotWords) != 1 {
		t.Fatalf("删除热门词不应改动历史或热门: %v / %v", app.search.history, app.search.hotWords)
	}

	// 选中历史词按 d：删除一条并持久化。
	app.search.suggestSel = 0
	cmd = app.deleteCmd()
	if len(app.search.history) != 0 || len(app.search.hotWords) != 1 {
		t.Fatalf("删除历史后应只剩热门词: %v / %v", app.search.history, app.search.hotWords)
	}
	if cmd == nil {
		t.Fatal("删除历史应返回持久化命令")
	}
	app.Update(cmd())

	// 再加一条历史后切回历史、清空：历史清空但热门推荐保留。
	app.search.history = []string{"周杰伦"}
	app.search.suggestSel = 0
	cmd = app.clearCmd()
	if cmd == nil {
		t.Fatal("清空历史应返回持久化命令")
	}
	app.Update(cmd())
	if len(app.search.history) != 0 {
		t.Fatalf("清空后历史应为空: %v", app.search.history)
	}
	if len(app.search.hotWords) != 1 {
		t.Fatalf("清空搜索历史不应清掉热门推荐: %v", app.search.hotWords)
	}
}

// TestSearchInputHistoryNavigation 校验输入框内上下键可浏览建议并回填输入框。
func TestSearchInputHistoryNavigation(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.history = []string{"晴天", "周杰伦"}
	app.search.hotWords = []string{"稻香"}
	app.search.focus = true
	app.search.input.Focus()

	app.handleSearchInput("down", tea.KeyPressMsg{Code: tea.KeyDown})
	if !app.search.suggestBrowsing || app.search.input.Value() != "晴天" {
		t.Fatalf("第一次下键应选中最前建议，browsing=%v input=%q", app.search.suggestBrowsing, app.search.input.Value())
	}
	app.handleSearchInput("down", tea.KeyPressMsg{Code: tea.KeyDown})
	if app.search.input.Value() != "周杰伦" {
		t.Fatalf("再按下键应到第二条，实际 %q", app.search.input.Value())
	}
	app.handleSearchInput("up", tea.KeyPressMsg{Code: tea.KeyUp})
	if app.search.input.Value() != "晴天" {
		t.Fatalf("上键应回到第一条，实际 %q", app.search.input.Value())
	}

	// 手动输入会退出历史浏览模式。
	app.handleSearchInput("x", runeKey('x'))
	if app.search.suggestBrowsing {
		t.Fatal("手动输入后应退出浏览模式")
	}
}

// TestSearchSuggestionClick 校验点击建议列表某一行会直接按该关键词搜索。
func TestSearchSuggestionClick(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.history = []string{"晴天"}
	app.search.hotWords = []string{"稻香"}
	app.search.keyword = ""
	app.viewContent()

	g := app.search.suggestGeom
	if g.count != 2 {
		t.Fatalf("应有 2 条建议，实际 %d", g.count)
	}
	app.handleMouse(clickAt(g.x0+3, g.y0+1))
	if app.search.keyword != "稻香" {
		t.Fatalf("点击第二条建议应按稻香搜索，实际 keyword=%q", app.search.keyword)
	}
}

// TestSearchSubmitRemembersKeyword 校验按回车搜索时会记录本地搜索历史。
func TestSearchSubmitRemembersKeyword(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSearch
	app.search.focus = true
	app.search.input.SetValue("  稻香  ")

	_, cmd := app.handleSearchInput("enter", tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("回车提交搜索应返回命令")
	}
	if app.search.keyword != "稻香" {
		t.Fatalf("搜索关键词应去掉首尾空格，实际 %q", app.search.keyword)
	}
	if len(app.search.history) != 1 || app.search.history[0] != "稻香" {
		t.Fatalf("搜索后应记录历史，实际 %v", app.search.history)
	}
}

// TestLoadHotWordsExtractsTitles 校验热门推荐词从热歌标题提取、去重并限制数量。
func TestLoadHotWordsExtractsTitles(t *testing.T) {
	src := &catalog.Source{
		ID: "kugou", Name: "酷狗音乐", Badge: "酷狗",
		HotFn: func(limit int) ([]model.Song, error) {
			return []model.Song{
				{Name: "晴天", Artist: "周杰伦"},
				{Name: "晴天", Artist: "翻唱"},
				{Name: " 稻香 "},
				{Name: ""},
			}, nil
		},
	}
	app := newTestApp(t)
	app.cat = catalog.NewWithSources([]*catalog.Source{src})
	app.sources = app.cat.Sources()
	app.search.hotTried = false

	cmd := app.loadSearchHotWordsCmd()
	if cmd == nil {
		t.Fatal("应能发起热门推荐词加载")
	}
	msg, ok := cmd().(hotWordsMsg)
	if !ok {
		t.Fatalf("应返回 hotWordsMsg，实际 %T", cmd())
	}
	app.Update(msg)
	if app.search.hotLabel != "酷狗音乐" {
		t.Fatalf("热门来源标签不对: %q", app.search.hotLabel)
	}
	want := []string{"晴天", "稻香"}
	if len(app.search.hotWords) != len(want) {
		t.Fatalf("热门词应为 %v，实际 %v", want, app.search.hotWords)
	}
	for i := range want {
		if app.search.hotWords[i] != want[i] {
			t.Fatalf("第 %d 个热门词应为 %q，实际 %q", i, want[i], app.search.hotWords[i])
		}
	}

	// 热歌接口失败时安静忽略，不影响搜索页。
	failSrc := &catalog.Source{ID: "kugou", Name: "酷狗音乐", Badge: "酷狗",
		HotFn: func(int) ([]model.Song, error) { return nil, errors.New("boom") }}
	app.cat = catalog.NewWithSources([]*catalog.Source{failSrc})
	app.sources = app.cat.Sources()
	app.search.hotTried = false
	if msg := app.loadSearchHotWordsCmd()(); msg != nil {
		app.Update(msg)
	}
	if len(app.search.hotWords) != len(want) {
		t.Fatalf("加载失败不应清掉已有热门词: %v", app.search.hotWords)
	}
}
