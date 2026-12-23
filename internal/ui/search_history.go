package ui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"music_demo/internal/catalog"
)

const searchHistoryLimitUI = 50

// searchSuggestion 是搜索框下方的一条建议：搜索历史或热门推荐词。
type searchSuggestion struct {
	keyword string
	hot     bool
}

// ---- 持久化 ----

// loadSearchHistoryCmd 启动时读取最近搜索关键词。
func (a *App) loadSearchHistoryCmd() tea.Cmd {
	if a.store == nil {
		return nil
	}
	return func() tea.Msg {
		items, err := a.store.SearchHistory(0)
		return searchHistoryMsg{items: items, err: err}
	}
}

// saveSearchHistoryCmd 把关键词写入数据库并回读最新列表。
func (a *App) saveSearchHistoryCmd(keyword string) tea.Cmd {
	if a.store == nil {
		return nil
	}
	return func() tea.Msg {
		if err := a.store.AddSearchHistory(keyword); err != nil {
			return searchHistoryMsg{err: err}
		}
		items, err := a.store.SearchHistory(0)
		return searchHistoryMsg{items: items, err: err}
	}
}

// deleteSearchHistoryCmd 删除一条搜索历史并回读最新列表。
func (a *App) deleteSearchHistoryCmd(keyword string) tea.Cmd {
	if a.store == nil {
		return nil
	}
	return func() tea.Msg {
		if err := a.store.RemoveSearchHistory(keyword); err != nil {
			return searchHistoryMsg{err: err}
		}
		items, err := a.store.SearchHistory(0)
		return searchHistoryMsg{items: items, err: err}
	}
}

// clearSearchHistoryCmd 清空搜索历史。
func (a *App) clearSearchHistoryCmd() tea.Cmd {
	if a.store == nil {
		return nil
	}
	return func() tea.Msg {
		if err := a.store.ClearSearchHistory(); err != nil {
			return searchHistoryMsg{err: err}
		}
		return searchHistoryMsg{items: nil}
	}
}

func (a *App) onSearchHistory(msg searchHistoryMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		a.setNotice("搜索历史读写失败: " + msg.err.Error())
		return a, nil
	}
	a.search.setHistory(msg.items)
	a.clampSuggestion()
	return a, nil
}

// ---- 热门推荐词 ----

// hotWordsSource 选择加载热门推荐词的来源：优先当前搜索来源，其次第一个支持热歌的来源。
func (a *App) hotWordsSource() *catalog.Source {
	if a.search.sourceIdx >= 0 && a.search.sourceIdx < len(a.sources) {
		if src := a.sources[a.search.sourceIdx]; src.HotFn != nil {
			return src
		}
	}
	for _, src := range a.sources {
		if src.HotFn != nil {
			return src
		}
	}
	return nil
}

// loadSearchHotWordsCmd 后台拉取热歌并提取标题作为搜索推荐词；失败时静默忽略。
func (a *App) loadSearchHotWordsCmd() tea.Cmd {
	src := a.hotWordsSource()
	if src == nil || a.search.hotTried {
		return nil
	}
	a.search.hotTried = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		songs, err := a.cat.HotSongs(ctx, src.ID, 20)
		if err != nil {
			return hotWordsMsg{source: src.ID, err: err}
		}
		words := make([]string, 0, 12)
		seen := make(map[string]bool, len(songs))
		for _, song := range songs {
			word := strings.TrimSpace(song.Title())
			key := strings.ToLower(word)
			if word == "" || seen[key] {
				continue
			}
			seen[key] = true
			words = append(words, word)
			if len(words) >= 12 {
				break
			}
		}
		return hotWordsMsg{source: src.ID, label: src.Name, words: words}
	}
}

func (a *App) onHotWords(msg hotWordsMsg) (tea.Model, tea.Cmd) {
	// 默认来源火热推荐只是锦上添花，失败不打扰用户。
	if msg.err != nil {
		return a, nil
	}
	if src := a.hotWordsSource(); src == nil || src.ID != msg.source {
		return a, nil
	}
	a.search.hotWords = append([]string(nil), msg.words...)
	a.search.hotLabel = msg.label
	a.clampSuggestion()
	return a, nil
}

// ---- 本地状态与建议 ----

// rememberSearchHistory 立即把关键词放到本地历史最前（数据库异步写入）。
func (a *App) rememberSearchHistory(keyword string) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return
	}
	a.search.setHistory(mergeSearchHistory(keyword, a.search.history))
	a.search.suggestSel = 0
	a.search.suggestOff = 0
	a.search.suggestBrowsing = false
}

// mergeSearchHistory 把 keyword 去重后插到最前，并限制最大条数。
func mergeSearchHistory(keyword string, items []string) []string {
	out := make([]string, 0, len(items)+1)
	out = append(out, keyword)
	for _, item := range items {
		if item == keyword || len(out) >= searchHistoryLimitUI {
			continue
		}
		out = append(out, item)
	}
	return out
}

// setHistory 替换历史列表并修正选择/滚动位置。
func (p *searchPane) setHistory(items []string) {
	p.history = append([]string(nil), items...)
	if len(p.history) == 0 {
		p.suggestSel, p.suggestOff = 0, 0
		p.suggestBrowsing = false
		return
	}
	p.suggestSel = clampInt(p.suggestSel, 0, len(p.history)-1)
	p.suggestOff = clampInt(p.suggestOff, 0, maxInt(len(p.history)-1, 0))
}

// removeHistoryItem 从本地列表删除一个关键词并修正光标。
func (p *searchPane) removeHistoryItem(keyword string) {
	for i, item := range p.history {
		if item != keyword {
			continue
		}
		p.history = append(p.history[:i], p.history[i+1:]...)
		if len(p.history) == 0 && len(p.hotWords) == 0 {
			p.suggestSel, p.suggestOff, p.suggestBrowsing = 0, 0, false
		}
		return
	}
}

func (p *searchPane) clearHistory() {
	p.history = nil
	p.suggestSel, p.suggestOff, p.suggestBrowsing = 0, 0, false
}

// allSuggestions 合并搜索历史与热门推荐词，去重后历史优先。
func (p *searchPane) allSuggestions() []searchSuggestion {
	out := make([]searchSuggestion, 0, len(p.history)+len(p.hotWords))
	seen := make(map[string]bool, len(p.history)+len(p.hotWords))
	add := func(keyword string, hot bool) {
		if keyword == "" || seen[keyword] {
			return
		}
		seen[keyword] = true
		out = append(out, searchSuggestion{keyword: keyword, hot: hot})
	}
	for _, keyword := range p.history {
		add(keyword, false)
	}
	for _, keyword := range p.hotWords {
		add(keyword, true)
	}
	return out
}

// suggestions 返回当前应展示的建议列表：输入时按关键词做本地过滤。
func (a *App) suggestions() []searchSuggestion {
	full := a.search.allSuggestions()
	q := strings.ToLower(strings.TrimSpace(a.search.input.Value()))
	if !a.search.focus || q == "" || a.search.suggestBrowsing {
		return full
	}
	filtered := make([]searchSuggestion, 0, len(full))
	for _, item := range full {
		if strings.Contains(strings.ToLower(item.keyword), q) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// searchShowingSuggestions 判断搜索页当前是否展示建议列表而不是搜索结果。
func (a *App) searchShowingSuggestions() bool {
	if a.tab != TabSearch {
		return false
	}
	if a.search.focus {
		return len(a.suggestions()) > 0
	}
	return a.search.keyword == "" && len(a.search.allSuggestions()) > 0
}

// suggestionRows 返回建议面板可见行数，与 viewSearch 的布局保持一致。
func (a *App) suggestionRows() int {
	return maxInt(a.mainHeight()-6, 1)
}

// selectedSuggestion 返回当前高亮的建议项。
func (a *App) selectedSuggestion() (searchSuggestion, bool) {
	items := a.suggestions()
	if len(items) == 0 {
		return searchSuggestion{}, false
	}
	idx := clampInt(a.search.suggestSel, 0, len(items)-1)
	return items[idx], true
}

// clampSuggestion 把建议选择与滚动位置修正到合法范围。
func (a *App) clampSuggestion() {
	n := len(a.suggestions())
	if n == 0 {
		a.search.suggestSel, a.search.suggestOff, a.search.suggestBrowsing = 0, 0, false
		return
	}
	a.search.suggestSel = clampInt(a.search.suggestSel, 0, n-1)
	a.ensureSuggestionVisible()
}

func (a *App) ensureSuggestionVisible() {
	visible := a.suggestionRows()
	scrollWindow(&a.search.suggestSel, &a.search.suggestOff, len(a.suggestions()), visible)
}

// moveSuggestion 在建议列表中上下移动选中项。
func (a *App) moveSuggestion(delta int) {
	n := len(a.suggestions())
	if n == 0 {
		return
	}
	a.search.suggestSel = clampInt(a.search.suggestSel+delta, 0, n-1)
	a.ensureSuggestionVisible()
}

// clickSuggestionRow 处理点击建议列表某一行：直接按该关键词搜索。
func (a *App) clickSuggestionRow(row int) tea.Cmd {
	g := a.search.suggestGeom
	items := a.suggestions()
	if row < 0 || row >= g.count {
		return nil
	}
	idx := g.start + row
	if idx < 0 || idx >= len(items) {
		return nil
	}
	a.search.suggestSel = idx
	return a.runSuggestionSearch(items[idx].keyword)
}

// runSuggestionSearch 用某个建议关键词发起搜索。
func (a *App) runSuggestionSearch(keyword string) tea.Cmd {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil
	}
	a.search.input.SetValue(keyword)
	a.search.input.CursorEnd()
	a.search.focus = false
	a.search.suggestBrowsing = false
	a.search.input.Blur()
	return a.runSearchCmd()
}

// suggestionStep 在搜索输入框内用上下键浏览建议并回填输入框。
func (a *App) suggestionStep(dir int) bool {
	full := a.search.allSuggestions()
	if len(full) == 0 {
		return false
	}
	if !a.search.suggestBrowsing {
		a.search.suggestBrowsing = true
		if dir > 0 {
			a.search.suggestSel = 0
		} else {
			a.search.suggestSel = len(full) - 1
		}
		a.search.suggestOff = 0
	} else {
		a.search.suggestSel = clampInt(a.search.suggestSel+dir, 0, len(full)-1)
	}
	a.ensureSuggestionVisible()
	if item, ok := a.selectedSuggestion(); ok {
		a.search.input.SetValue(item.keyword)
		a.search.input.CursorEnd()
	}
	return true
}
