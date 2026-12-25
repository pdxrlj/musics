package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// View 渲染整个界面并按 Bubble Tea v2 声明式视图设置全屏、鼠标、窗口标题与封面图层。
func (a *App) View() tea.View {
	content := a.viewContent()
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion // 开启鼠标：点标签、点行、滚轮、拖进度条
	v.WindowTitle = "music-tui"
	if len(a.frameImages) > 0 && !a.conptyIterm() {
		v.Images = append([]tea.Image(nil), a.frameImages...)
	}
	return v
}

// viewContent 渲染整个界面：左侧导航 + 主内容区 + 两行播放条 + 状态栏。
func (a *App) viewContent() string {
	if a.width <= 0 || a.height <= 0 {
		return "正在加载 ..."
	}
	// 整屏共用一份状态快照。
	a.status = a.player.Status()
	// 每帧重新登记的鼠标命中区与图像请求。
	a.nowBar = barHit{}
	a.bottomBar = barHit{}
	a.discoverGeom = discoverGeom{}
	a.rankGeom = rankGeom{}
	a.accountHitOK = false
	a.artReqs = a.artReqs[:0]
	a.visibleCovers = a.visibleCovers[:0]

	out := lipgloss.JoinVertical(lipgloss.Left,
		a.viewMainArea(),
		a.viewPlayerBar(),
		// 播放控制条与底部快捷键栏之间留一行空白，两行不再挤在一起。
		spaces(a.width),
		a.viewStatusBar(),
	)
	out = fitLines(out, a.height)
	// 封面占位符要在整帧定位好之后再换成图形序列。
	out = a.applyArtOverlay(out)
	return clipLines(out, a.width)
}

// frameStatus 返回本帧使用的播放状态：View 开头抓一次，各渲染函数共用。
func (a *App) frameStatus() media.Status {
	if a.status.Song != nil {
		return a.status
	}
	return a.player.Status()
}

// fitLines 把整帧行数严格对齐到终端高度，多裁少补。
func fitLines(s string, h int) string {
	if h <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// clipLines 按显示宽裁掉超宽行（保留 ANSI 样式）。
func clipLines(s string, w int) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if styledWidth(line) > w {
			lines[i] = cutWidth(line, w)
		}
	}
	return strings.Join(lines, "\n")
}

// ---- 外壳尺寸 ----

// sidebarWidth 返回左侧导航栏宽度；终端太窄时返回 0（改用顶部一行标签）。
func (a *App) sidebarWidth() int {
	if a.width < 84 {
		return 0
	}
	return clampInt(a.width*17/100, 18, 22)
}

// mainOrigin 返回主内容区在整屏里的起始列与起始行。
func (a *App) mainOrigin() (x, y int) {
	if sw := a.sidebarWidth(); sw > 0 {
		return sw, 0
	}
	return 0, 1 // 窄屏顶部导航占 1 行
}

// bodyHeight 返回导航 + 主内容区共用的行数（总高减去播放条 2 行、间隔 1 行与状态栏 1 行）。
func (a *App) bodyHeight() int {
	h := a.height - 4
	if h < 6 {
		h = 6
	}
	return h
}

// sidebarNavTop 是侧边栏里第一个导航项所在的行号（品牌 2 行 + 空行 + NAV 标签）。
const sidebarNavTop = 4

// navSpans 返回本帧导航项（侧边栏或窄屏顶部标签）的屏幕命中区。
func (a *App) navSpans() []tabSpan {
	spans := make([]tabSpan, 0, len(tabTitles))
	if sw := a.sidebarWidth(); sw > 0 {
		for i := range tabTitles {
			y := sidebarNavTop + i
			spans = append(spans, tabSpan{x0: 0, x1: sw - 2, y0: y, y1: y, tab: Tab(i)})
		}
		return spans
	}
	_, compact := a.compactNav()
	return compact
}

// tabSpan 是一个导航项在屏幕上的命中区间。
type tabSpan struct {
	x0, x1 int
	y0, y1 int
	tab    Tab
}

// hit 判断点击坐标是否落在该导航项内。
func (s tabSpan) hit(x, y int) bool {
	return x >= s.x0 && x <= s.x1 && y >= s.y0 && y <= s.y1
}

func (a *App) viewMainArea() string {
	h := a.bodyHeight()
	sw := a.sidebarWidth()
	if sw == 0 {
		nav, _ := a.compactNav()
		return nav + "\n" + a.viewMain(a.width, h-1)
	}
	side := a.viewSidebar(sw-1, h)
	main := strings.Split(a.viewMain(a.width-sw, h), "\n")
	return strings.Join(joinColumns(side, sw-1, main), "\n")
}

// joinColumns 把左栏补齐到 leftW 后接竖线与右栏。
func joinColumns(left []string, leftW int, right []string) []string {
	rows := maxInt(len(left), len(right))
	out := make([]string, 0, rows)
	for i := 0; i < rows; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, padStyled(l, leftW)+styleBorder.Render("│")+r)
	}
	return out
}

// ---- 侧边栏 ----

// 侧边栏导航与标题统一只用文字：符号字形在不同终端里容易被渲染成彩色 emoji
// 或大小参差的图标，去掉后各平台显示一致、对齐也更稳。
func (a *App) viewSidebar(w, h int) []string {
	lines := make([]string, 0, h)
	// 品牌行右侧放一枚很轻的登录提示（整块仍可点击），不再在导航下面占一整行按钮。
	brand := " " + gradientText("MUSIC TUI", rgbViolet, rgbPink)
	accountHint := styleFaint.Render("u 登录")
	if gap := w - styledWidth(brand) - styledWidth(accountHint); gap > 0 {
		start := styledWidth(brand) + gap
		lines = append(lines, brand+spaces(gap)+accountHint)
		a.accountHit = tabSpan{x0: start, x1: start + styledWidth(accountHint) - 1, y0: 0, y1: 0}
		a.accountHitOK = true
	} else {
		lines = append(lines, padStyled(brand, w))
	}
	lines = append(lines, padStyled(" "+styleFaint.Render("terminal player"), w))
	lines = append(lines, padStyled("", w))
	if a.navFocus {
		lines = append(lines, padStyled(" "+styleAccent.Render("NAV · 焦点"), w))
	} else {
		lines = append(lines, padStyled(" "+styleFaint.Render("NAV"), w))
	}
	for i := range tabTitles {
		lines = append(lines, a.sidebarNavLine(i, w))
	}
	if a.navFocus {
		lines = append(lines, padStyled(" "+styleAccent.Render(truncate("j/k 切页 · 右进入", w-2)), w))
	} else {
		lines = append(lines, padStyled(" "+styleFaint.Render(truncate("1-6 / tab 切页", w-2)), w))
	}

	bottom := a.sidebarBottom(w)
	// 空间够就把播放信息贴到底部，不够就紧跟在导航下面。
	if rem := h - len(lines); rem > len(bottom) {
		for len(lines) < h-len(bottom) {
			lines = append(lines, padStyled("", w))
		}
	}
	for _, line := range bottom {
		if len(lines) >= h {
			break
		}
		lines = append(lines, line)
	}
	for len(lines) < h {
		lines = append(lines, padStyled("", w))
	}
	return lines[:h]
}

func (a *App) sidebarNavLine(i, w int) string {
	title := tabTitles[i]
	nameW := maxInt(w-3, 4)
	if Tab(i) == a.tab {
		label := styleSelected.Render(padRight(" "+title, w-2))
		return styleAccent.Render("▌") + label + " "
	}
	fg := styleMuted
	if a.navFocus {
		fg = styleText
	}
	return "  " + fg.Render(padRight(title, nameW)) + " "
}

// sidebarBottom 生成侧边栏底部的「正在播放」卡片与队列信息。
func (a *App) sidebarBottom(w int) []string {
	var lines []string
	st := a.frameStatus()
	if st.Song == nil {
		lines = append(lines,
			padStyled(" "+styleFaint.Render("NOW PLAYING"), w),
			padStyled(" "+styleFaint.Render(truncate("未在播放", w-2)), w),
		)
	} else {
		song := *st.Song
		lines = append(lines, padStyled(" "+styleFaint.Render("NOW PLAYING"), w))
		art := a.thumb(song.Key(), song.SourceID, 6, 3)
		infoW := maxInt(w-6-2, 6)
		info := []string{
			styleBold.Render(truncate(song.Title(), infoW)),
			styleMuted.Render(truncate(song.Singer(), infoW)),
		}
		for _, row := range joinCover(info, art, 1) {
			lines = append(lines, padStyled(" "+row, w))
		}
		ratio := playRatio(st)
		playing := st.State == media.StatePlaying
		lines = append(lines, padStyled(" "+gradientBar(maxInt(w-2, 4), ratio, playing), w))
	}
	// 队列与来源数
	foot := "队列 " + strconv.Itoa(a.queue.Index()+1) + "/" + strconv.Itoa(a.queue.Len()) +
		" · " + strconv.Itoa(len(a.sources)) + " 源"
	lines = append(lines, padStyled(" "+styleFaint.Render(truncate(foot, w-2)), w))
	return lines
}

// ---- 窄屏顶部导航 ----

// compactNav 生成窄屏下的单行导航，并返回各标签的命中区间。
func (a *App) compactNav() (string, []tabSpan) {
	left := " " + gradientText("MUSIC TUI", rgbViolet, rgbPink) + " "
	// 窄屏也把淡色的登录提示紧跟在品牌后面；命中区只覆盖这几个字。
	accountHint := styleFaint.Render("u 登录")
	hintStart := styledWidth(left) + 1
	left += " " + accountHint + " "
	a.accountHit = tabSpan{x0: hintStart, x1: hintStart + styledWidth(accountHint) - 1, y0: 0, y1: 0}
	a.accountHitOK = true
	spans := make([]tabSpan, 0, len(tabTitles))
	for i, title := range tabTitles {
		label := fmt.Sprintf("%d %s", i+1, title)
		styled := styleTabOff.Render(label)
		if Tab(i) == a.tab {
			styled = styleTabOn.Render(label)
		}
		start := styledWidth(left)
		left += styled + " "
		spans = append(spans, tabSpan{x0: start, x1: start + styledWidth(styled) - 1, y0: 0, y1: 0, tab: Tab(i)})
	}
	if gap := a.width - styledWidth(left); gap > 0 {
		// 最右侧仍保留帮助入口。
		help := styleFaint.Render("? 帮助")
		if hw := styledWidth(help); gap >= hw {
			left += spaces(gap-hw) + help
		}
	}
	return padStyled(left, a.width), spans
}

// ---- 主内容区 ----

func (a *App) viewMain(w, h int) string {
	var content string
	switch {
	case a.picker.open:
		content = a.viewSourcePicker(w, h)
	case a.accounts.open:
		content = a.viewAccounts(w, h)
	case a.now.open:
		content = a.viewNowPlaying(w, h)
	case a.detail.open:
		content = a.viewDetail(w, h)
	case a.showError:
		content = a.viewError(w, h)
	case a.showHelp:
		content = a.viewHelp(w, h)
	case a.tab == TabDiscover:
		content = a.viewDiscover(w, h)
	case a.tab == TabSearch:
		content = a.viewSearch(w, h)
	case a.tab == TabRank:
		content = a.viewRank(w, h)
	case a.tab == TabHistory:
		content = a.viewLibrary(w, h, &a.history)
	case a.tab == TabSettings:
		content = a.viewSettings(w, h)
	default:
		content = a.viewLibrary(w, h, &a.favs)
	}
	return content
}

// viewPageHeader 渲染每个页面顶部的一行：强调竖条 + 标题 + 副标题 + 右侧信息。
func (a *App) viewPageHeader(title, sub, right string, w int) string {
	left := " " + styleAccent.Render("▌") + " " + styleBold.Render(title)
	if sub != "" {
		left += styleFaint.Render("  " + truncate(sub, maxInt(w-styledWidth(left)-styledWidth(right)-4, 6)))
	}
	gap := w - styledWidth(left) - styledWidth(right)
	if gap < 1 {
		return padStyled(left, w)
	}
	return left + spaces(gap) + right
}

// ---- 搜索页 ----

// searchHeroRows 返回搜索结果面板顶部「正在浏览」预览区占用的行数。
// 行数够时给 8 行，封面块能按接近正方形的比例展示。
func (a *App) searchHeroRows() int {
	panelH := a.mainHeight() - 1 - 3
	switch {
	case panelH >= 16:
		return 8
	case panelH >= 13:
		return 5
	}
	return 0
}

// searchHeroArtW 返回预览条封面宽度：按行数取接近正方形的尺寸，并给右侧信息留够宽度。
func (a *App) searchHeroArtW(innerW, rows int) int {
	w := artWidthFor(rows)
	if w > innerW-24 {
		w = maxInt(innerW-24, 9)
	}
	return w
}

// searchHeroRect 返回搜索页预览区左侧封面在整屏里的命中范围，供鼠标换源。
func (a *App) searchHeroRect() (x0, x1, y0, y1 int, ok bool) {
	if a.searchShowingSuggestions() {
		return 0, 0, 0, 0, false
	}
	heroRows := a.searchHeroRows()
	if heroRows <= 0 {
		return 0, 0, 0, 0, false
	}
	ox, oy := a.mainOrigin()
	artW := a.searchHeroArtW(a.width-a.sidebarWidth()-2, heroRows)
	x0 = ox + 1
	x1 = x0 + artW - 1
	y0 = oy + 5 // 页头 1 + 输入面板 3 + 结果面板顶边 1
	y1 = y0 + heroRows - 1
	return x0, x1, y0, y1, true
}

func (a *App) viewSearch(w, h int) string {
	lines := make([]string, 0, h)
	sub := "跨平台聚合搜索"
	if a.search.keyword != "" {
		sub = "「" + a.search.keyword + "」"
	}
	if a.search.sourceIdx >= 0 {
		if _, name, _ := a.searchSourceInfo(); name != "" {
			sub = name + " · " + sub
		}
	}
	if a.search.loading {
		sub += " · 检索中 …"
	}
	sortText := "排序 " + a.search.sortMode.Label() + a.search.sortMode.Arrow(a.search.sortDesc)
	right := styleMuted.Render(sortText) + styleFaint.Render("  o 换字段 · O 方向") + " "
	showSuggestions := a.searchShowingSuggestions()
	if showSuggestions {
		right = styleMuted.Render("搜索建议") + styleFaint.Render("  ↑/↓ 选择 · enter 搜索") + " "
	}
	lines = append(lines, a.viewPageHeader("搜索", sub, right, w))

	body := h - 1
	if body < 6 {
		return strings.Join(lines, "\n")
	}
	// 搜索输入面板（3 行）
	inputLine := " " + a.search.input.View()
	hint := keyHints("/", "输入", "enter", "播放", "s", "换源")
	if a.search.focus {
		hint = keyHints("enter", "搜索", "esc", "退出输入", "↑/↓", "建议")
		if showSuggestions {
			hint = keyHints("↑/↓", "选择", "enter", "搜索", "esc", "退出输入")
		}
	} else if showSuggestions {
		hint = keyHints("j/k", "选择", "enter", "搜索", "d", "删除历史", "c", "清空")
	}
	if gap := (w - 2) - styledWidth(inputLine) - styledWidth(hint) - 1; gap >= 1 {
		inputLine += spaces(gap) + hint
	}
	lines = append(lines, panelLines("搜索框", "", []string{padStyled(inputLine, w-2)}, w, 3, a.search.focus)...)

	// 结果面板 / 搜索建议面板
	panelH := body - 3
	if showSuggestions {
		lines = append(lines, a.searchSuggestionPanel(w, panelH)...)
	} else {
		lines = append(lines, a.searchResultPanel(w, panelH)...)
	}
	return strings.Join(lines, "\n")
}

// searchSuggestionPanel 渲染搜索建议（历史 + 热门推荐）：上下选、回车搜索、d 删历史、c 清空。
func (a *App) searchSuggestionPanel(w, panelH int) []string {
	items := a.suggestions()
	visible := maxInt(panelH-2, 1)
	start, end := scrollWindow(&a.search.suggestSel, &a.search.suggestOff, len(items), visible)
	ox, oy := a.mainOrigin()
	// 页头 1 + 搜索框 3 + 面板顶边 1 = 5，第一行在 oy+6。
	a.search.suggestGeom = suggestionGeom{x0: ox, x1: ox + w - 1, y0: oy + 6, count: end - start, start: start}
	inner := make([]string, 0, visible)
	for i := 0; i < visible; i++ {
		if i < end-start {
			idx := start + i
			inner = append(inner, a.renderSuggestionRow(items[idx], idx+1, idx == a.search.suggestSel, w-2))
		} else {
			inner = append(inner, "")
		}
	}
	title := "搜索建议"
	switch {
	case len(a.search.history) == 0 && len(a.search.hotWords) > 0:
		title = "热门推荐"
	case len(a.search.history) > 0 && len(a.search.hotWords) == 0:
		title = "搜索历史"
	}
	right := strconv.Itoa(len(items)) + " 条"
	return panelLines(title, right, inner, w, panelH, !a.search.focus || a.search.suggestBrowsing)
}

// renderSuggestionRow 渲染一条搜索建议，宽度恰为 width。
func (a *App) renderSuggestionRow(item searchSuggestion, rank int, selected bool, width int) string {
	rankW := 4
	tagW := 4
	kwW := maxInt(width-2-rankW-1-1-tagW, 4)
	keyword := truncate(item.keyword, kwW)
	tag := "历史"
	if item.hot {
		tag = "热门"
	}
	if selected {
		bg := colorSelect
		var b strings.Builder
		b.WriteString(paint("▌ ", colorSelText, true, bg, true))
		b.WriteString(paint(padLeft(strconv.Itoa(rank), rankW), colorSelSub, false, bg, true))
		b.WriteString(paint(" "+padRight(keyword, kwW), colorSelText, true, bg, true))
		b.WriteString(paint(" "+padRight(tag, tagW), colorSelSub, false, bg, true))
		return padStyled(b.String(), width)
	}
	tagSt := styleAccent
	if item.hot {
		tagSt = stylePink
	}
	return padStyled(styleFaint.Render("  "+padLeft(strconv.Itoa(rank), rankW))+
		" "+styleText.Render(padRight(keyword, kwW))+
		" "+tagSt.Render(padRight(tag, tagW)), width)
}

func (a *App) searchResultPanel(w, panelH int) []string {
	innerW := w - 2
	heroRows := a.searchHeroRows()
	body := make([]string, 0, panelH-2)
	if heroRows > 0 {
		body = append(body, a.searchHero(innerW, heroRows)...)
	}
	body = append(body, a.viewColumnHeader(innerW))
	rows := panelH - 2 - heroRows - 1
	body = append(body, a.renderList(&a.search.list, innerW, rows, a.searchPlaceholder(), false)...)

	title := "搜索结果"
	if a.search.keyword != "" {
		title = "搜索结果 · " + a.search.keyword
	}
	right := strconv.Itoa(a.search.list.Len()) + " 首"
	return panelLines(title, right, body, w, panelH, true)
}

// searchHero 渲染结果面板顶部的预览条：左侧封面，右侧当前选中歌曲的信息。
func (a *App) searchHero(innerW, rows int) []string {
	artW := a.searchHeroArtW(innerW, rows)
	infoW := maxInt(innerW-artW-2, 10)

	song, ok := a.search.list.Selected()
	var (
		art  []string
		info []string
	)
	if ok {
		art = a.artBlock(song.Key(), song.SourceID, artW, rows)
		meta := song.SourceName
		if q := song.QualityLabel(); q != "" {
			meta += " · " + q
		}
		if ext := strings.ToUpper(strings.TrimSpace(song.Ext)); ext != "" {
			meta += " " + ext
		}
		meta += " · " + song.DurationLabel()
		info = []string{
			styleBold.Render(truncate(song.Title(), infoW)),
			styleMuted.Render(truncate(song.Singer()+" · "+nowAlbum(song), infoW)),
			sourceDot(song.SourceID) + " " + styleFaint.Render(truncate(meta, infoW-2)),
			keyHints("enter", "播放", "f", "收藏", "i", "详情", "a", "队列"),
		}
	} else {
		sourceID, name, hint := a.searchSourceInfo()
		art = cover(sourceID, artW, rows)
		info = []string{
			styleBold.Render(truncate(name, infoW)),
			styleMuted.Render(truncate(hint, infoW)),
			styleFaint.Render(truncate(strconv.Itoa(len(a.sources))+" 个平台并发检索，结果按轮次交错排列", infoW)),
			keyHints("s", "换源", "/", "输入", "enter", "播放", "i", "详情"),
		}
	}
	// 信息块在封面高度内垂直居中，别让下方空出一大块。
	for i := range info {
		info[i] = truncate(info[i], infoW)
	}
	if padTop := (rows - len(info)) / 2; padTop > 0 {
		info = append(make([]string, padTop), info...)
	}
	out := make([]string, 0, rows)
	for i, row := range joinCover(info, art, 2) {
		if i >= rows {
			break
		}
		out = append(out, padStyled(row, innerW))
	}
	return out
}

// searchSourceInfo 返回当前搜索来源的标识、名称与说明。
func (a *App) searchSourceInfo() (sourceID, name, hint string) {
	sourceID, name = "", "全部来源"
	hint = strconv.Itoa(len(a.sources)) + " 个平台并发检索，结果按轮次交错排列"
	if a.search.sourceIdx >= 0 && a.search.sourceIdx < len(a.sources) {
		src := a.sources[a.search.sourceIdx]
		sourceID, name, hint = src.ID, src.Name, "只检索这一个来源"
	}
	return
}

// viewSourcePicker 渲染来源选择浮层：居中圆角框，↑/↓ 或 j/k 选择、enter 确认、esc 取消。
// 选项多于可见行时以当前项为中心滚动，并在底部显示「当前位置/总数」。
func (a *App) viewSourcePicker(w, h int) string {
	items := a.pickerItems()
	if len(items) == 0 {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, styleMuted.Render("当前没有可选的音乐源"))
	}
	cursor := clampInt(a.picker.cursor, 0, len(items)-1)
	cur := ""
	if cursor >= 0 && cursor < len(items) {
		cur = items[cursor].name
	}
	boxW := clampInt(w*42/100, 32, 48)
	if boxW > w-4 {
		boxW = maxInt(w-4, 14)
	}
	// Lip Gloss v2 的 Width 包含边框与内边距：边框 2 列 + 左右内边距 4 列。
	contentW := maxInt(boxW-6, 8)
	lines := []string{styleSectionTitle.Render(truncate("选择音乐源 · "+cur, contentW)), ""}

	maxRows := maxInt(h-9, 3)
	start := 0
	if len(items) > maxRows {
		// 居中式滚动：当前项尽量落在可见区中间，让上下还有多少项一眼可见。
		start = clampInt(cursor-maxRows/2, 0, len(items)-maxRows)
	}
	end := minInt(start+maxRows, len(items))
	for i := start; i < end; i++ {
		label := items[i].name
		if note := items[i].note; note != "" {
			suffix := " · " + note
			label = truncate(label, maxInt(contentW-4-textWidth(suffix), 4)) + suffix
		}
		label = truncate(label, contentW-4)
		if i == cursor {
			lines = append(lines, styleSelected.Render(" "+padRight("› "+label, contentW-2)+" "))
		} else if items[i].note != "" {
			lines = append(lines, styleMuted.Render("  "+label))
		} else {
			lines = append(lines, styleText.Render("  "+label))
		}
	}
	hint := fmt.Sprintf("%d/%d · enter 确认 · esc取消", cursor+1, len(items))
	lines = append(lines, "", styleFaint.Render(truncate(hint, contentW)))

	// 浮层在整屏里的位置：Place 垂直居中，内部首项之前有边框 1 + 内边距 1 + 标题 2 行。
	boxH := len(lines) + 4
	_, oy := a.mainOrigin()
	top := maxInt((h-boxH)/2, 0)
	a.picker.geom = pickerGeometry{top: oy + top + 4, count: end - start, start: start}
	box := styleHelpBox.Width(contentW + 6).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

// viewColumnHeader 渲染歌曲列表的列名。
func (a *App) viewColumnHeader(w int) string {
	layout := newRowLayout(maxInt(w-2, 20))
	head := "     " + padLeft("#", 4) + " " +
		padRight("曲名", layout.titleW)
	if layout.showArtist {
		head += spaces(rowGap) + padRight("歌手", layout.artistW) + " "
	}
	head += padLeft("时长", rowDurW)
	if layout.showBadge {
		head += " " + padRight("来源", rowBadgeW)
	}
	return styleColHead.Render(padRight(head, layout.width))
}

func (a *App) searchPlaceholder() string {
	switch {
	case a.search.loading:
		return "正在检索各平台 ..."
	case a.search.keyword == "":
		return "按 / 输入关键词后回车，可跨源聚合搜索；按 1 看今日推荐，按 3 看排行榜"
	case a.search.list.Len() == 0:
		return "没有找到相关歌曲，试试换个关键词或按 s 换来源"
	default:
		return ""
	}
}

// ---- 历史 / 收藏页 ----

func (a *App) viewLibrary(w, h int, pane *libraryPane) string {
	title, placeholder := "播放历史", "还没有播放记录，去 搜索 或 排行 里挑一首吧"
	hint := "d 删除 · c 清空 · enter 播放 · i 详情 · A 全部播放"
	if pane.kind == kindFavorites {
		title, placeholder = "我的收藏", "还没有收藏，在列表里按 f 或进入详情页按 f 即可收藏"
		hint = "d 取消收藏 · enter 播放 · i 详情 · A 全部播放"
	}
	lines := []string{a.viewPageHeader(title, strconv.Itoa(pane.list.Len())+" 首", styleFaint.Render(hint)+"  ", w)}
	body := h - 1
	if body < 3 {
		return strings.Join(lines, "\n")
	}
	inner := make([]string, 0, body-2)
	rows := body - 2 - 1
	if pane.list.Len() == 0 {
		inner = append(inner, emptyState(rows, w-2, placeholder)...)
	} else {
		inner = append(inner, a.viewColumnHeader(w-2))
		inner = append(inner, a.renderList(&pane.list, w-2, rows, placeholder, false)...)
	}
	lines = append(lines, panelLines(title, strconv.Itoa(pane.list.Len())+" 首", inner, w, body, true)...)
	return strings.Join(lines, "\n")
}

// emptyState 在列表为空时给出一块居中的提示：说明 + 操作建议。
func emptyState(rows, w int, msg string) []string {
	if rows < 1 {
		rows = 1
	}
	out := make([]string, 0, rows)
	msgLine := styleMuted.Render(truncate(msg, maxInt(w-4, 8)))
	hintLine := styleFaint.Render("按 ? 查看全部快捷键")
	content := []string{"", msgLine, "", hintLine}
	top := maxInt((rows-len(content))/2, 0)
	for i := 0; i < rows; i++ {
		idx := i - top
		if idx >= 0 && idx < len(content) {
			out = append(out, padStyled(centerText(content[idx], w), w))
		} else {
			out = append(out, padStyled("", w))
		}
	}
	return out
}

// centerText 按显示宽度居中，返回宽度恰好为 w 的字符串（兼容带样式文本）。
func centerText(s string, w int) string {
	cw := styledWidth(s)
	if cw >= w {
		return padStyled(s, w)
	}
	left := (w - cw) / 2
	return spaces(left) + s + spaces(w-cw-left)
}

// ---- 通用歌曲列表 ----

func (a *App) renderList(list *songList, width, visible int, placeholder string, showRank bool) []string {
	if visible < 1 {
		visible = 1
	}
	if len(list.songs) == 0 {
		lines := []string{styleFaint.Render("  " + placeholder)}
		for len(lines) < visible {
			lines = append(lines, "")
		}
		return lines
	}

	layout := newRowLayout(maxInt(width-2, 20))
	playing := a.playingKey()
	start, end := list.window(visible)

	lines := make([]string, 0, visible)
	for i := start; i < end; i++ {
		lines = append(lines, a.renderRow(list.songs[i], i, layout, list.cursor == i, playing, showRank))
	}
	for len(lines) < visible {
		lines = append(lines, "")
	}
	return lines
}

// paint 用指定前景/背景/粗细渲染一段文本。
func paint(s string, fg color.Color, bold bool, bg color.Color, hasBg bool) string {
	st := lipgloss.NewStyle().Foreground(fg)
	if bold {
		st = st.Bold(true)
	}
	if hasBg {
		st = st.Background(bg)
	}
	return st.Render(s)
}

// medalColor 返回榜单前三名的奖牌色：金、银、铜。
func medalColor(rank int) color.Color {
	switch rank {
	case 1:
		return colorAmber
	case 2:
		return colorSilver
	case 3:
		return colorBronze
	}
	return colorFaint
}

func (a *App) renderRow(song catalog.Song, index int, layout rowLayout, selected bool, playing string, showRank bool) string {
	isPlaying := song.Key() == playing
	bg := colorSelect

	marker := "  "
	if isPlaying {
		marker = beatFrame(a.anim) + " "
	} else if selected {
		marker = "» "
	}

	number := strconv.Itoa(index + 1)
	rank := index + 1
	if showRank && song.Rank > 0 {
		number = strconv.Itoa(song.Rank)
		rank = song.Rank
	}
	num := padLeft(number, 3) + " "
	fav := false
	if a.favorites[song.Key()] {
		fav = true
	}

	var b strings.Builder
	// 前导 2 列：选中行最左侧是强调竖条。
	if selected {
		b.WriteString(paint("▌ ", colorAccent, true, bg, true))
	} else {
		b.WriteString("  ")
	}
	// 标记 2 列
	switch {
	case isPlaying:
		b.WriteString(paint(marker, colorGreen, true, bg, selected))
	case selected:
		b.WriteString(paint(marker, colorAccent, true, bg, true))
	default:
		b.WriteString(marker)
	}
	// 序号 4 列
	switch {
	case selected:
		b.WriteString(paint(num, colorAccent, true, bg, true))
	case isPlaying:
		b.WriteString(paint(num, colorGreen, true, bg, false))
	case showRank && rank <= 3:
		b.WriteString(paint(num, medalColor(rank), true, bg, false))
	default:
		b.WriteString(paint(num, colorFaint, false, bg, false))
	}
	// 收藏 2 列
	if fav {
		b.WriteString(paint("* ", colorAccent2, true, bg, selected))
	} else {
		b.WriteString(paint("  ", colorText, false, bg, selected))
	}
	// 曲名
	titleFg := colorText
	titleBold := false
	switch {
	case selected:
		titleFg, titleBold = colorSelText, true
	case isPlaying:
		titleFg, titleBold = colorGreen, true
	}
	b.WriteString(paint(padRight(song.Title(), layout.titleW), titleFg, titleBold, bg, selected))
	// 歌手
	if layout.showArtist {
		b.WriteString(paint(spaces(rowGap), colorMuted, false, bg, selected))
		artistFg := colorMuted
		if selected {
			artistFg = colorSelSub
		}
		b.WriteString(paint(padRight(song.Singer(), layout.artistW), artistFg, false, bg, selected))
		b.WriteString(paint(" ", colorMuted, false, bg, selected))
	}
	// 时长
	durFg := colorFaint
	if selected {
		durFg = colorSelSub
	}
	b.WriteString(paint(padLeft(song.DurationLabel(), rowDurW), durFg, false, bg, selected))
	// 来源
	if layout.showBadge {
		b.WriteString(paint(" ", colorMuted, false, bg, selected))
		if selected {
			b.WriteString(paint(padRight("● "+truncate(song.Badge(), rowBadgeW-2), rowBadgeW), colorSelText, false, bg, true))
		} else {
			b.WriteString(sourceTag(song.SourceID, song.Badge(), rowBadgeW))
		}
	}

	row := b.String()
	if gap := layout.width - styledWidth(row); gap > 0 {
		row += paint(spaces(gap), colorText, false, bg, selected)
	}
	return row
}

// beatFrame 返回一个随 tick 变化的播放指示符。
func beatFrame(anim int) string {
	frames := []string{"▁", "▃", "▅", "▇", "▅", "▃"}
	return frames[anim%len(frames)]
}

// ---- 播放条 ----

// volumeMeter 返回 10 格音量条。
func volumeMeter(volume float64) string {
	volume = clampFloat(volume, 0, 1)
	filled := clampInt(int(volume*10+0.5), 0, 10)
	on := lipgloss.NewStyle().Foreground(colorAccent).Render(strings.Repeat("▮", filled))
	off := styleFaint.Render(strings.Repeat("▯", 10-filled))
	return on + off
}

// viewPlayerBar 渲染底部两行播放条：上面是整宽进度线，下面是控制条。
func (a *App) viewPlayerBar() string {
	w := a.width
	st := a.frameStatus()

	// 第一行：进度线（整宽，鼠标按下即跳转并开始拖动）。
	var progress string
	if st.Song == nil {
		progress = styleBorder.Render(strings.Repeat("─", w))
	} else {
		progress = gradientBar(w, playRatio(st), st.State == media.StatePlaying)
		if st.State == media.StateError {
			progress = styleError.Render(truncate("播放失败："+st.Message+"   按 e 查看 · enter 重试", w))
		}
		a.bottomBar = barHit{row: a.bodyHeight(), x0: 0, x1: w - 1}
	}

	// 第二行：控制条。
	if st.Song == nil {
		// 空闲时只保留状态与音量，快捷键提示统一交给最底部状态栏，避免两行重复。
		left := " " + styleMuted.Render("未在播放")
		right := volumeMeter(st.Volume) + " " + styleMuted.Render(fmt.Sprintf("%3.0f%%", st.Volume*100))
		mid := left
		if gap := w - styledWidth(left) - styledWidth(right) - 1; gap > 0 {
			mid = left + spaces(gap) + right
		}
		return progress + "\n" + padStyled(mid, w)
	}

	// 左侧状态配色：播放中绿、暂停强调色、出错红色、其余淡显。
	titleStyle := styleBold
	switch st.State {
	case media.StatePlaying:
		titleStyle = lipgloss.NewStyle().Bold(true).Foreground(colorGreen)
	case media.StatePaused, media.StateLoading:
		titleStyle = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)
	case media.StateError:
		titleStyle = styleError.Bold(true)
	case media.StateFinished:
		titleStyle = styleMuted.Bold(true)
	}

	// 左侧：歌名 + 歌手 + 音质 + 来源胶囊。
	left := " " + titleStyle.Render(truncate(st.Song.Title(), 24)) +
		styleMuted.Render(" · "+truncate(st.Song.Singer(), 14))
	if quality := st.Song.QualityLabel(); quality != "" {
		left += styleFaint.Render("  " + quality)
	}
	left += " " + sourceBadgePill(st.Song.SourceID, st.Song.Badge(), rowBadgeW)
	leftLite := " " + titleStyle.Render(truncate(st.Song.Title(), 18))

	// 右侧：时间 + 音量。
	clockText := fmt.Sprintf("%s / %s", clock(st.Position), clock(st.Duration))
	rightFull := styleMuted.Render(clockText) + "  " + volumeMeter(st.Volume) + " " +
		styleMuted.Render(fmt.Sprintf("%3.0f%%", st.Volume*100))
	rightLite := styleMuted.Render(clockText)

	// 中间：传输控制。全部用 ASCII 文本，避免不同终端把符号渲染成彩色 emoji。
	pauseIcon := ">"
	if st.State == media.StatePlaying {
		pauseIcon = "||"
	}
	controls := styleAccent.Render("<<") + "  " +
		styleAccent.Render(pauseIcon) +
		"  " + styleAccent.Render(">>")

	line := ""
	switch {
	case w >= 96:
		inner := w - styledWidth(left) - styledWidth(rightFull) - styledWidth(controls)
		if inner >= 2 {
			gapL := inner / 2
			line = left + spaces(gapL) + controls + spaces(inner-gapL) + rightFull
		}
	}
	if line == "" {
		gap := w - styledWidth(left) - styledWidth(rightLite)
		if gap >= 2 {
			line = left + spaces(gap) + rightLite
		} else {
			gap = w - styledWidth(leftLite) - styledWidth(rightLite)
			if gap >= 2 {
				line = leftLite + spaces(gap) + rightLite
			} else {
				line = leftLite
			}
		}
	}
	return progress + "\n" + padStyled(line, w)
}

// ---- 状态栏 ----

func (a *App) viewStatusBar() string {
	// 右端固定显示离开方式：根界面是退出，二级页/浮层是按 q 返回。
	quit := " q 退出 "
	if a.width < 60 {
		quit = " q退出 "
	}
	if a.accounts.open {
		quit = " q 关闭 "
		if a.width < 60 {
			quit = " q关闭 "
		}
	} else if a.now.open || a.detail.open || a.showHelp || a.showError || a.picker.open {
		quit = " q 返回 "
		if a.width < 60 {
			quit = " q返回 "
		}
	}
	quitW := styledWidth(quit)
	bodyW := maxInt(a.width-quitW, 10)

	var body string
	switch {
	case a.noticeText != "" && !a.noticeAt.IsZero() && time.Since(a.noticeAt) < 8*time.Second &&
		!strings.HasPrefix(a.noticeText, "播放失败"):
		text := truncate(" "+a.noticeText, bodyW)
		if strings.Contains(a.noticeText, "退出播放器") {
			body = styleError.Render(text)
		} else {
			body = styleNotice.Render(text)
		}
	case a.tab == TabSearch && a.search.focus:
		if a.searchShowingSuggestions() {
			body = keyHints("↑/↓", "选择", "enter", "搜索", "esc", "退出输入")
		} else {
			body = keyHints("enter", "搜索", "esc", "退出输入", "tab", "切到排行")
		}
	default:
		body = a.statusHint()
	}
	if bw := styledWidth(body); bw > bodyW {
		body = cutWidth(body, bodyW)
	}

	gap := maxInt(a.width-styledWidth(body)-quitW, 0)
	return body + spaces(gap) + styleFaint.Render(quit)
}

// statusHint 根据终端宽度与当前页面给出底部快捷键提示。
func (a *App) statusHint() string {
	if a.accounts.open {
		if a.accounts.sourceID != "" {
			if a.width < 60 {
				return keyHints("enter", "重试", "esc", "返回")
			}
			return keyHints("enter", "重新生成", "esc", "取消并返回", "q", "关闭")
		}
		if a.width < 60 {
			return keyHints("j/k", "选择", "enter", "登录", "esc", "关闭")
		}
		return keyHints("↑/↓", "选择平台", "enter", "扫码登录", "x", "退出登录", "esc", "关闭")
	}
	if a.plFilterFocus {
		if a.width < 60 {
			return keyHints("↑/↓", "选歌单", "enter", "看歌曲", "esc", "清空")
		}
		return keyHints("输入", "过滤歌单", "↑/↓", "选歌单", "enter", "看歌曲", "esc", "清空/退出")
	}
	if a.navFocus {
		return keyHints("j/k", "切换页面", "右/enter", "进入内容", "esc", "退出侧栏")
	}
	if a.picker.open {
		if a.width < 60 {
			return keyHints("j/k", "选择", "enter", "确定", "esc", "取消")
		}
		return keyHints("j/k", "选择来源", "enter", "确定", "esc", "取消")
	}
	if a.now.open {
		switch {
		case a.width < 60:
			return keyHints("space", "暂停", "n/p", "切歌", "esc", "返回")
		case a.width < 96:
			return keyHints("space", "暂停", "n/p", "切歌", "[/]", "快进", "+/-", "音量", "esc", "返回")
		default:
			return keyHints("space", "暂停/继续", "n/p", "切歌", "[/]", "快退/快进 5s", "+/-", "音量", "f", "收藏", "esc", "返回")
		}
	}
	if a.detail.open {
		switch {
		case a.width < 60:
			return keyHints("esc", "返回", "enter", "播放")
		case a.width < 96:
			return keyHints("j/k", "滚动歌词", "enter", "播放", "f", "收藏", "esc", "返回")
		default:
			return keyHints("j/k", "滚动歌词", "g/G", "首尾", "enter", "播放", "f", "收藏", "esc", "返回")
		}
	}
	if a.showError {
		return keyHints("esc", "关闭")
	}
	if a.showHelp {
		return keyHints("? / esc", "关闭帮助")
	}
	if a.tab == TabDiscover {
		if a.discover.focus == 1 {
			switch {
			case a.width < 60:
				return keyHints("j/k", "选择", "/", "过滤", "f", "置顶", "s", "换源")
			case a.width < 96:
				return keyHints("j/k", "选歌单", "/", "过滤歌单", "f", "收藏置顶", "enter", "看歌曲", "s", "换源")
			default:
				return keyHints("j/k", "选歌单", "/", "过滤", "f", "收藏置顶", "enter", "看歌曲", "s", "换源", "u", "账号")
			}
		}
		switch {
		case a.width < 60:
			return keyHints("j/k", "选择", "右", "下一栏", "s", "换源", "?", "帮助")
		case a.width < 96:
			return keyHints("j/k", "选择", "左/右", "切换栏", "enter", "进入", "s", "换源")
		default:
			return keyHints("j/k", "选择", "左/右", "切换 分类/歌单/歌曲", "enter", "播放", "s", "换源", "r", "刷新", "?", "帮助")
		}
	}
	if a.tab == TabRank {
		switch {
		case a.width < 60:
			return keyHints("j/k", "选榜", "右", "歌曲", "s", "换源", "?", "帮助")
		case a.width < 96:
			return keyHints("j/k", "选榜单", "右", "进歌曲", "s", "换源", "i", "详情")
		default:
			return keyHints("j/k", "选榜单", "右/enter", "进歌曲", "enter", "播放", "s", "换源", "i", "详情", "?", "帮助")
		}
	}
	if a.tab == TabSettings {
		if a.settingsConfirm {
			if a.width < 60 {
				return keyHints("enter", "确认清空", "esc", "取消")
			}
			return keyHints("enter", "确认清空", "esc", "取消", "r", "刷新")
		}
		if a.width < 60 {
			return keyHints("↑/↓", "选择", "enter", "确定", "r", "刷新")
		}
		if a.settingsCursor == settingsItemMode {
			return keyHints("↑/↓", "选择项目", "←/→", "切换播放模式", "enter", "切换", "r", "刷新")
		}
		return keyHints("↑/↓", "选择项目", "enter", "清空（需再确认）", "r", "刷新", "space", "播放/暂停")
	}
	// 播放中优先显示控制键与播放页入口。
	if a.tab == TabSearch && a.searchShowingSuggestions() {
		if a.width < 60 {
			return keyHints("j/k", "选择", "enter", "搜索", "d", "删除")
		}
		return keyHints("j/k", "选建议", "enter", "搜索", "d", "删历史", "c", "清空", "/", "输入")
	}
	playing := a.frameStatus().Song != nil
	switch {
	case a.width < 60:
		if playing {
			return keyHints("space", "暂停", "v", "播放页", "?", "帮助")
		}
		return keyHints("1-6", "切换页面", "?", "帮助")
	case a.width < 96:
		if playing {
			return keyHints("space", "暂停", "n/p", "切歌", "v", "播放页", "i", "详情", "?", "帮助")
		}
		return keyHints("1-6", "切换页面", "/", "搜索", "enter", "播放", "?", "帮助")
	default:
		if playing {
			return keyHints("space", "暂停/继续", "n/p", "切歌", "v", "播放页", "i", "详情", "o", "排序", "?", "帮助")
		}
		return keyHints("1-6", "切换页面", "/", "搜索", "enter", "播放", "i", "详情", "o", "排序", "?", "帮助")
	}
}

// ---- 帮助 / 错误 ----

func (a *App) viewHelp(w, h int) string {
	entries := [][2]string{
		{"1-6 / tab", "切换页面 / 循环切换标签页"},
		{"j/k g/G", "移动光标 / 跳到首尾行"},
		{"左/右", "切换栏位；最左进入侧栏"},
		{"enter / i / v", "播放或进下一栏 / 歌曲详情 / 正在播放"},
		{"space / n / p", "暂停/继续 · 上一首 / 下一首"},
		{"f / a / A", "收藏 / 加入队列 / 全部播放"},
		{"h/l [ ]", "后退 / 前进 5 秒"},
		{"- / =", "音量 -5% / +5%"},
		{"esc / q", "返回上一步 / 退出（ctrl+c 同 q）"},
		{"/ / o / O", "聚焦搜索框 / 切换搜索排序字段与方向"},
		{"s / r", "选择音乐源 / 刷新当前列表"},
		{"来源列表", "标有「无推荐 / 无榜单 / 仅搜索」的平台确认后会转到搜索页并使用该来源"},
		{"设置页", "↑/↓ 选项 · ←/→ 或 enter 切换播放模式 · enter 清空缓存需再次确认 · esc 取消 · space 播放/暂停"},
		{"/ （歌单栏）", "过滤歌单：输入歌单名/作者关键词，esc 清空退出"},
		{"f （歌单栏）", "收藏并置顶 / 取消收藏当前歌单（跨来源全局置顶）"},
		{"u", "账号登录：网易云 / QQ 音乐 / 酷狗 / 哔哩哔哩扫码登录"},
		{"d / c / e / ?", "删除历史或取消收藏 / 清空历史 / 失败原因 / 帮助"},
		{"ctrl+l / 鼠标", "清屏重绘 / 点选 · 滚轮 · 拖进度条 · 双击进详情"},
	}

	keyW := 0
	for _, entry := range entries {
		if kw := textWidth(entry[0]); kw > keyW {
			keyW = kw
		}
	}
	lines := make([]string, 0, len(entries)+3)
	lines = append(lines, "快捷键")
	for _, entry := range entries {
		key := styleKeyCap.Render(" " + padRight(entry[0], keyW) + " ")
		lines = append(lines, key+" "+styleText.Render(entry[1]))
	}
	lines = append(lines, styleFaint.Render("当前封面渲染："+a.imgProto.label()+"（--image kitty/iterm2/sixel/quadrant/off 可切换）"))

	box := overlayBox(styleAccent, lines, w, h)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

// viewError 展示最近一次播放失败的完整原因与排查建议。
func (a *App) viewError(w, h int) string {
	st := a.frameStatus()
	reason := a.lastErr
	if reason == "" {
		reason = st.Message
	}
	if reason == "" {
		reason = "暂时没有记录到错误"
	}

	lines := []string{
		"播放失败",
		"",
		"原因：" + reason,
		"",
		"可以这样排查：",
		"1. 换一个音乐源（s）或换一首歌，某些平台有版权/区域限制",
		"2. 网络波动时重新按 enter 试一次",
		"3. m4a/aac 需要 ffmpeg，未安装时请选择 mp3/flac 歌曲",
		"4. 无声但进度在走：检查系统输出设备与音量",
		"",
		"esc 关闭",
	}

	box := overlayBox(styleError, lines, w, h)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

// overlayBox 把文本行装进居中的圆角浮层，超出窗口宽高时裁剪。
// 首行用 head 样式渲染，放不下时在末尾提示。
func overlayBox(head lipgloss.Style, lines []string, w, h int) string {
	maxContentW := maxInt(w-6, 10) // 边框 2 列 + 内边距 4 列
	maxRows := maxInt(h-4, 1)      // 边框 2 行 + 内边距 2 行

	body := make([]string, 0, len(lines))
	body = append(body, lines...)
	if len(body) > maxRows {
		keep := maxRows - 1
		if keep < 1 {
			keep = 1
		}
		body = append(body[:keep], "… 放大窗口可看全部")
	}
	for i, line := range body {
		body[i] = truncate(line, maxContentW)
	}

	width := 8
	for _, line := range body {
		if tw := textWidth(line); tw > width {
			width = tw
		}
	}
	if len(body) > 0 {
		body[0] = head.Render(body[0])
	}
	// Lip Gloss v2 的 Width 含边框（2）与左右内边距（4），总宽 = 内容宽 + 6。
	return styleHelpBox.Width(width + 6).Render(strings.Join(body, "\n"))
}

// ---- 小工具 ----

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clampFloat(v, low, high float64) float64 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// padStyled 按显示宽度把可能带样式的字符串裁剪并补齐到 w。
func padStyled(s string, w int) string {
	s = truncate(s, w)
	if gap := w - styledWidth(s); gap > 0 {
		return s + spaces(gap)
	}
	return s
}

// noLineStart 判断标点是否不该出现在行首（中文排版避头点）。
func noLineStart(r rune) bool {
	switch r {
	case '，', '。', '、', '；', '：', '！', '？', '）', '》', '」', '』', '】', '…', '—',
		',', '.', ';', ':', '!', '?', ')', ']', '}':
		return true
	}
	return false
}

// wrapText 按显示宽度把文本折成最多 maxLines 行，超出部分在末行加省略号。
// 会避开行首标点：标点放不下时把上一行最后一个字一起带到下一行。
func wrapText(s string, w, maxLines int) []string {
	if w < 2 || maxLines < 1 {
		return nil
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var lines []string
	var cur []rune
	curW := 0
	truncated := false
	flush := func() {
		lines = append(lines, string(cur))
		cur = cur[:0]
		curW = 0
	}
	for _, r := range s {
		if r == '\n' {
			flush()
			if len(lines) >= maxLines {
				truncated = true
				break
			}
			continue
		}
		rw := runeWidth(r)
		if curW+rw > w && len(cur) > 0 {
			var carry []rune
			if noLineStart(r) && len(cur) > 1 {
				last := cur[len(cur)-1]
				carry = append(carry, last)
				curW -= runeWidth(last)
				cur = cur[:len(cur)-1]
			}
			flush()
			if len(lines) >= maxLines {
				truncated = true
				break
			}
			for _, cr := range carry {
				cur = append(cur, cr)
				curW += runeWidth(cr)
			}
		}
		cur = append(cur, r)
		curW += rw
	}
	if !truncated && len(cur) > 0 {
		if len(lines) < maxLines {
			lines = append(lines, string(cur))
		} else {
			truncated = true
		}
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		truncated = true
	}
	if truncated && len(lines) > 0 {
		lines[len(lines)-1] = truncate(lines[len(lines)-1]+"…", w)
	}
	return lines
}
