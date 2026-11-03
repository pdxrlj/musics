package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// View 渲染整个界面。
func (a *App) View() string {
	if a.width <= 0 || a.height <= 0 {
		return "正在加载 ..."
	}
	// 整屏共用一份状态快照。
	a.status = a.player.Status()
	// 播放页进度条的命中区每帧重新登记，不在播放页时就是零值。
	a.nowBar = barHit{}
	out := lipgloss.JoinVertical(lipgloss.Left,
		a.viewHeader(),
		a.viewBody(),
		a.viewPlayerBar(),
		a.viewStatusBar(),
	)
	// 超宽行会被终端或 lipgloss 折行，统一裁到终端宽度。
	return fitLines(clipLines(out, a.width), a.height)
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
			lines[i] = ansi.Truncate(line, w, "")
		}
	}
	return strings.Join(lines, "\n")
}

// ---- 顶栏（标签可点击） ----

// tabSpan 是一个标签在顶栏上的横向命中区间。
type tabSpan struct {
	x0, x1 int
	tab    Tab
}

// headerLayout 生成顶栏左侧内容，并返回各标签的横向区间供鼠标命中。
func (a *App) headerLayout() (string, []tabSpan) {
	left := styleTitle.Render("♪ MUSIC TUI")
	spans := make([]tabSpan, 0, len(tabTitles))
	for i, title := range tabTitles {
		label := fmt.Sprintf("%d %s", i+1, title)
		styled := styleTabOff.Render(label)
		if Tab(i) == a.tab {
			styled = styleTabOn.Render(label)
		}
		start := styledWidth(left) + 1
		left += " " + styled
		spans = append(spans, tabSpan{x0: start, x1: start + styledWidth(styled) - 1, tab: Tab(i)})
	}
	return left, spans
}

func (a *App) viewHeader() string {
	left, _ := a.headerLayout()
	right := styleMuted.Render(a.headerRight(a.width - styledWidth(left) - 2))
	gap := a.width - styledWidth(left) - styledWidth(right)
	if gap < 1 {
		return padStyled(left, a.width)
	}
	return left + spaces(gap) + right
}

// headerRight 按优先级拼右侧信息，超宽时自动丢弃次要项。
func (a *App) headerRight(maxW int) string {
	var parts []string
	if st := a.frameStatus(); st.Song != nil {
		icon := "▶"
		switch st.State {
		case media.StatePaused:
			icon = "❚❚"
		case media.StateLoading:
			icon = "◌"
		case media.StateError:
			icon = "✕"
		case media.StateFinished:
			icon = "■"
		}
		parts = append(parts, icon+" "+truncate(st.Song.Title(), 16))
	}
	if a.queue.Len() > 0 {
		parts = append(parts, fmt.Sprintf("队列 %d/%d", a.queue.Index()+1, a.queue.Len()))
	}
	parts = append(parts, fmt.Sprintf("%d 源", len(a.sources)))

	chosen := ""
	for i := len(parts) - 1; i >= 0; i-- {
		next := parts[i]
		if chosen != "" {
			next += " · " + chosen
		}
		if textWidth(next) > maxW {
			break
		}
		chosen = next
	}
	if chosen == "" {
		return ""
	}
	return chosen + " "
}

// ---- 主体 ----

// bodyRowOffset / bodyColOffset 是面板内容相对整屏的偏移（顶栏 1 行 + 边框 1 行）。
const (
	bodyRowOffset = 2
	bodyColOffset = 1
)

func (a *App) viewBody() string {
	innerW := a.width - 2
	innerH := a.bodyHeight() - 2

	var content string
	switch {
	case a.picker.open:
		content = a.viewSourcePicker(innerW, innerH)
	case a.now.open:
		content = a.viewNowPlaying(innerW, innerH)
	case a.detail.open:
		content = a.viewDetail(innerW, innerH)
	case a.showError:
		content = a.viewError(innerW, innerH)
	case a.showHelp:
		content = a.viewHelp(innerW, innerH)
	case a.tab == TabSearch:
		content = a.viewSearch(innerW, innerH)
	case a.tab == TabRank:
		content = a.viewRank(innerW, innerH)
	case a.tab == TabHistory:
		content = a.viewLibrary(innerW, innerH, &a.history)
	default:
		content = a.viewLibrary(innerW, innerH, &a.favs)
	}

	return stylePane.Width(innerW).Height(innerH).Render(content)
}

// ---- 搜索页 ----

func (a *App) viewSearch(w, h int) string {
	lines := make([]string, 0, h)
	lines = append(lines, a.viewSearchInputLine(w))
	lines = append(lines, a.viewSourceCard(w)...)
	lines = append(lines, styleFaint.Render(strings.Repeat("─", maxInt(w, 8))))
	lines = append(lines, a.viewColumnHeader(w))

	listH := h - (1 + searchCoverH + 1 + 1)
	lines = append(lines, a.renderList(&a.search.list, w, listH, a.searchPlaceholder(), false)...)
	return strings.Join(lines, "\n")
}

// viewSearchInputLine 把搜索框与排序状态放在同一行。
func (a *App) viewSearchInputLine(w int) string {
	input := " " + a.search.input.View()
	chip := styleChip.Render("排序 "+a.search.sortMode.Label()+a.search.sortMode.Arrow(a.search.sortDesc)) +
		styleFaint.Render(" o/O ")
	gap := w - styledWidth(input) - styledWidth(chip)
	if gap < 1 {
		return padStyled(input, w)
	}
	return input + spaces(gap) + chip
}

// viewSourceCard 渲染来源卡片：左侧 ASCII 封面，右侧来源信息与操作提示。
func (a *App) viewSourceCard(w int) []string {
	sourceID, name, hint := "", "全部来源",
		strconv.Itoa(len(a.sources))+" 个来源并发检索，结果按轮次交错"
	if a.search.sourceIdx >= 0 && a.search.sourceIdx < len(a.sources) {
		src := a.sources[a.search.sourceIdx]
		sourceID, name, hint = src.ID, src.Name, "只检索这一个来源"
	}

	total := len(a.search.list.songs)
	pending := ""
	if a.search.loading {
		pending = " · 检索中"
	}

	infoW := maxInt(w-searchCoverW-2, 10)
	info := []string{
		styleAccent.Render(gemFor(sourceID)+" "+name) +
			styleFaint.Render("  "+strconv.Itoa(len(a.sources))+" 个音乐源"),
		styleMuted.Render(hint + pending),
		styleFaint.Render("s 选择来源 · 点封面也能选 · / 输入 · i 详情"),
		styleFaint.Render("当前 " + strconv.Itoa(total) + " 首 · 排序 " + a.search.sortMode.Label() +
			a.search.sortMode.Arrow(a.search.sortDesc) + "（o 换字段 · O 换方向）"),
	}
	for i, line := range info {
		info[i] = truncate(line, infoW)
	}

	art := cover(sourceID, searchCoverW, searchCoverH)
	rows := joinCover(info, art, 2)
	for i, row := range rows {
		rows[i] = padStyled(row, w)
	}
	return rows
}

// viewColumnHeader 渲染歌曲列表的列名。
func (a *App) viewColumnHeader(w int) string {
	layout := newRowLayout(maxInt(w-2, 20))
	head := "    " + padLeft("序号", 4) + " " +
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
		return "按 / 输入关键词后回车，可跨源聚合搜索；按 2 看看各平台排行榜"
	case a.search.list.Len() == 0:
		return "没有找到相关歌曲，试试换个关键词或按 s 换来源"
	default:
		return ""
	}
}

// ---- 排行页 ----

func (a *App) viewRank(w, h int) string {
	leftW := a.rankLeftWidth()
	rightW := w - leftW - 1

	leftLines := a.renderRankLists(leftW, h)
	rightLines := a.renderRankSongs(rightW, h)

	rows := maxInt(len(leftLines), len(rightLines))
	out := make([]string, 0, rows)
	for i := 0; i < rows; i++ {
		left, right := "", ""
		if i < len(leftLines) {
			left = leftLines[i]
		}
		if i < len(rightLines) {
			right = rightLines[i]
		}
		out = append(out, padStyled(left, leftW)+styleFaint.Render("│")+right)
	}
	return strings.Join(out, "\n")
}

func (a *App) renderRankLists(width, height int) []string {
	srcName, srcID, srcPos := "", "", ""
	if a.rank.srcIdx < len(a.rankSources) {
		srcName = a.rankSources[a.rank.srcIdx].Name
		srcID = a.rankSources[a.rank.srcIdx].ID
		srcPos = " " + strconv.Itoa(a.rank.srcIdx+1) + "/" + strconv.Itoa(len(a.rankSources))
	}

	lines := []string{padStyled(
		styleSectionTitle.Render(" ♛ 榜单")+" "+styleMuted.Render(truncate(srcName+srcPos, maxInt(width-9, 4))),
		width)}

	// 左栏顶部的 3 行小封面。
	for _, line := range cover(srcID, maxInt(width-1, 9), 3) {
		lines = append(lines, padStyled(" "+line, width))
	}
	// 封面下方的换源入口：按 s 或点击此处。
	lines = append(lines, padStyled(styleFaint.Render(truncate(" s 换源 ›", maxInt(width-1, 4))), width))

	visible := height - rankHeaderRows
	if visible < 1 {
		visible = 1
	}
	if a.rank.loading && len(a.rank.lists) == 0 {
		lines = append(lines, styleFaint.Render(" 加载中 ..."))
	}
	start, end := a.rank.rankWindow(visible)
	for i := start; i < end; i++ {
		label := truncate(a.rank.lists[i].Name, width-3)
		text := " " + label
		switch {
		case i == a.rank.listSel && a.rank.focus == 0:
			lines = append(lines, styleSelected.Render(padRight(text, width)))
		case i == a.rank.listSel:
			lines = append(lines, styleAccent.Render(padRight(text, width)))
		default:
			lines = append(lines, padRight(text, width))
		}
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func (a *App) renderRankSongs(width, height int) []string {
	title := "按要求选一个榜单"
	if a.rank.listName != "" {
		title = a.rank.listName
	}
	count := strconv.Itoa(a.rank.songs.Len())
	head := styleSectionTitle.Render(" "+truncate(title, maxInt(width-12, 6))) +
		styleMuted.Render("  "+count+" 首")

	lines := []string{padStyled(head, width)}
	lines = append(lines, a.renderList(&a.rank.songs, width, height-1, a.rankPlaceholder(), true)...)
	return lines
}

func (a *App) rankPlaceholder() string {
	switch {
	case a.rank.loading:
		return "加载中 ..."
	case len(a.rank.lists) == 0:
		return "正在拉取榜单，稍等一下；按 s 可换一个音乐源"
	default:
		return "↑↓ 选榜单 · → 或 enter 进入歌曲 · enter 播放 · s 换音乐源"
	}
}

// ---- 来源选择浮层 ----

// sourcePickerLines 生成浮层内容，并返回第一个选项所在行号。
func (a *App) sourcePickerLines() ([]string, int) {
	items := a.pickerItems()
	title := "选择音乐源"
	if a.tab == TabRank {
		title = "选择榜单来源"
	}

	labelW := 0
	for _, it := range items {
		if w := textWidth(it.name); w > labelW {
			labelW = w
		}
	}
	cur := a.pickerCursor()

	lines := []string{title, ""}
	first := len(lines)
	for i, it := range items {
		text := padRight(strconv.Itoa(i+1)+" "+it.name, labelW+3)
		mark := "  "
		if i == cur {
			mark = " ●" // 当前生效的来源
		}
		switch {
		case i == a.picker.cursor:
			lines = append(lines, "▸ "+styleSelected.Render(text+mark))
		case i == cur:
			lines = append(lines, "  "+styleAccent.Render(text+mark))
		default:
			lines = append(lines, "  "+text+mark)
		}
	}
	lines = append(lines, "", "↑↓ 选择 · enter 确认 · esc 取消 · 数字直选")
	return lines, first
}

func (a *App) viewSourcePicker(w, h int) string {
	lines, first := a.sourcePickerLines()
	box := overlayBox(styleAccent, lines, w, h)
	bh := lipgloss.Height(box)

	// 记录选项的屏幕位置供鼠标命中，浮层被裁剪时（高度不足）不记录。
	a.picker.geom = pickerGeometry{}
	if bh == len(lines)+4 {
		a.picker.geom = pickerGeometry{
			top:   2 + (h-bh)/2 + 2 + first,
			count: len(lines) - first - 2,
		}
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

// ---- 历史 / 收藏页 ----

func (a *App) viewLibrary(w, h int, pane *libraryPane) string {
	title, placeholder, gem := "播放历史", "还没有播放记录，去 1 搜索 或 2 排行 里挑一首吧", "❖"
	hint := "d 删除 · c 清空 · enter 播放 · i 详情 · A 全部播放"
	if pane.kind == kindFavorites {
		title, placeholder = "我的收藏", "还没有收藏，在列表里按 f 或进入详情页按 f 即可收藏"
		hint = "d 取消收藏 · enter 播放 · i 详情 · A 全部播放"
	}

	head := styleSectionTitle.Render(" "+gem+" "+title) +
		styleMuted.Render("  "+strconv.Itoa(pane.list.Len())+" 首")
	if hintW := w - styledWidth(head) - 1; hintW >= 10 {
		head += styleFaint.Render(truncate("   ("+hint+")", hintW))
	}

	lines := []string{padStyled(head, w)}
	lines = append(lines, a.renderList(&pane.list, w, h-1, placeholder, false)...)
	return strings.Join(lines, "\n")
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

func (a *App) renderRow(song catalog.Song, index int, layout rowLayout, selected bool, playing string, showRank bool) string {
	isPlaying := song.Key() == playing

	marker := "  "
	if isPlaying {
		marker = beatFrame(a.anim) + " "
	} else if selected {
		marker = "» "
	}

	number := strconv.Itoa(index + 1)
	if showRank && song.Rank > 0 {
		number = strconv.Itoa(song.Rank)
	}
	num := padLeft(number, 3) + " "

	fav := " "
	if a.favorites[song.Key()] {
		fav = "♥"
	}

	row := "  " + marker + num + fav + padRight(song.Title(), layout.titleW)
	if layout.showArtist {
		row += spaces(rowGap) + padRight(song.Singer(), layout.artistW) + " "
	}
	row += padLeft(song.DurationLabel(), rowDurW)
	if layout.showBadge {
		row += " " + badgeText(song)
	}
	row = padRight(row, layout.width)

	switch {
	case selected:
		return styleSelected.Render(row)
	case isPlaying:
		return stylePlaying.Render(row)
	default:
		return row
	}
}

// beatFrame 返回一个随 tick 变化的播放指示符。
func beatFrame(anim int) string {
	frames := []string{"▁", "▃", "▅", "▇", "▅", "▃"}
	return frames[anim%len(frames)]
}

// ---- 播放条 ----

func (a *App) viewPlayerBar() string {
	separator := styleFaint.Render(strings.Repeat("─", maxInt(a.width, 10)))
	st := a.frameStatus()

	if st.Song == nil {
		line := " " + styleMuted.Render("♪ 未在播放") +
			styleFaint.Render("   ·   enter 播放 · v 播放页 · i 详情 · 2 排行榜 · ? 帮助")
		bar := " " + styleBarOff.Render(strings.Repeat("─", maxInt(a.width-1, 4)))
		return separator + "\n" + padStyled(line, a.width) + "\n" + bar
	}

	icon, iconStyle := "▶", stylePlaying
	switch st.State {
	case media.StatePaused:
		icon, iconStyle = "❚❚", styleAccent
	case media.StateLoading:
		icon, iconStyle = "◌", styleAccent
	case media.StateError:
		icon, iconStyle = "✕", styleError
	case media.StateFinished:
		icon, iconStyle = "■", styleMuted
	}

	left := " " + iconStyle.Render(icon) + " " + styleAccent.Render(truncate(st.Song.Title(), 34)) +
		styleMuted.Render(" · "+truncate(st.Song.Singer(), 20))
	if quality := st.Song.QualityLabel(); quality != "" {
		left += styleFaint.Render("  " + quality)
	}
	left += styleFaint.Render("  [" + st.Song.Badge() + "]")
	if st.Engine != "" {
		left += styleFaint.Render(" " + st.Engine)
	}

	// 加载中显示阶段；出错时原因在下方单独展示，这里不复述。
	if st.Message != "" && st.State != media.StateError {
		left += styleMuted.Render("  " + truncate(st.Message, 46))
	}

	right := fmt.Sprintf("%s / %s  vol %3.0f%% ", clock(st.Position), clock(st.Duration), st.Volume*100)
	gap := a.width - styledWidth(left) - styledWidth(right)
	if gap < 1 {
		right = fmt.Sprintf("%s/%s ", clock(st.Position), clock(st.Duration))
		gap = a.width - styledWidth(left) - styledWidth(right)
	}
	if gap < 0 {
		gap = 0
	}
	line := left + spaces(gap) + styleMuted.Render(right)

	barWidth := maxInt(a.width-1, 4)
	a.bottomBar = barHit{row: a.bodyHeight() + 2 + bodyRowOffset, x0: 1, x1: barWidth}
	ratio := 0.0
	if st.Duration > 0 {
		ratio = float64(st.Position) / float64(st.Duration)
	}
	ratio = clampFloat(ratio, 0, 1)
	filled := clampInt(int(ratio*float64(barWidth)), 0, barWidth)

	bar := " " + styleBarOn.Render(strings.Repeat("━", filled)) +
		styleBarOff.Render(strings.Repeat("─", barWidth-filled))
	if st.State == media.StateError {
		bar = " " + styleError.Render(truncate("播放失败："+st.Message+"   按 e 查看原因 / enter 重试", barWidth))
	}

	return separator + "\n" + line + "\n" + bar
}

// ---- 状态栏 ----

func (a *App) viewStatusBar() string {
	// 右端固定显示离开方式：根界面是退出，二级页/浮层是按 q 返回。
	quit := " q 退出 "
	if a.width < 60 {
		quit = " q退出 "
	}
	if a.now.open || a.detail.open || a.showHelp || a.showError || a.picker.open {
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
		body = styleFaint.Render(truncate(" 输入模式：enter 搜索 · esc 退回列表 · / 重新输入", bodyW))
	case a.detail.open:
		body = styleFaint.Render(truncate(" enter 播放 · f 收藏 · a 队列 · j/k 滚动歌词 · esc 返回", bodyW))
	default:
		body = styleFaint.Render(truncate(" "+a.statusHint(), bodyW))
	}

	gap := maxInt(a.width-styledWidth(body)-quitW, 0)
	return body + spaces(gap) + styleFaint.Render(quit)
}

// statusHint 根据终端宽度给出底部快捷键提示。
func (a *App) statusHint() string {
	if a.now.open {
		switch {
		case a.width < 60:
			return "space 暂停 · n/p 切歌 · esc 返回"
		case a.width < 96:
			return "space 暂停 · n/p 切歌 · [/] 快进 · +/- 音量 · esc 返回"
		default:
			return "space 暂停/继续 · n/p 切歌 · [/] 快退/快进 5s · +/- 音量 · f 收藏 · a 队列 · esc 返回"
		}
	}
	if a.tab == TabRank {
		switch {
		case a.width < 60:
			return "↑↓ 选榜 · → 歌曲 · s 换源 · ? 帮助"
		case a.width < 96:
			return "↑↓ 选榜单 · → 进歌曲 · s 换源 · i 详情 · ? 帮助"
		default:
			return "↑↓ 选榜单 · → 或 enter 进歌曲 · enter 播放 · s 换源 · i 详情 · esc 返回 · ? 帮助"
		}
	}
	// 播放中优先显示控制键与播放页入口。
	playing := a.frameStatus().Song != nil
	switch {
	case a.width < 60:
		if playing {
			return "space 暂停 · v 播放页 · ?帮助"
		}
		return "1搜索 2排行 3历史 4收藏 · ?帮助"
	case a.width < 96:
		if playing {
			return "space 暂停 · n/p 切歌 · v 播放页 · i 详情 · ? 帮助"
		}
		return "1 搜索 · 2 排行 · 3 历史 · 4 收藏 · i 详情 · ? 帮助"
	default:
		if playing {
			return "space 暂停/继续 · n/p 切歌 · v 播放页 · i 详情 · o 排序 · esc 返回 · ? 帮助"
		}
		return "1 搜索 · 2 排行(榜单) · 3 历史 · 4 收藏 · / 搜索 · enter 播放 · i 详情 · o 排序 · esc 返回 · ? 帮助"
	}
}

// ---- 帮助 / 错误 ----

func (a *App) viewHelp(w, h int) string {
	entries := [][2]string{
		{"1 / 2 / 3 / 4", "切换 搜索 / 排行(榜单) / 历史 / 收藏"},
		{"tab, shift+tab", "循环切换标签页"},
		{"/", "聚焦搜索框"},
		{"enter", "播放选中歌曲（详情页内同样可播放）"},
		{"i / v", "歌曲详情（信息卡 + 粒子盘） / 正在播放（全屏粒子视觉 + 跟随歌词）"},
		{"esc", "返回上一步；在主界面连按两次退出（等同 q）"},
		{"o / O", "搜索结果切换排序字段 / 方向"},
		{"A", "从列表第一首开始连续播放"},
		{"a", "把选中歌曲加入播放队列"},
		{"space", "暂停 / 继续"},
		{"n / p", "下一首 / 上一首"},
		{"← / → 或 [ / ]", "后退 / 前进 5 秒（排行榜页←/→切栏）"},
		{"- / =", "音量 -5% / +5%"},
		{"f", "收藏 / 取消收藏"},
		{"d", "删除历史 / 取消收藏"},
		{"c", "清空播放历史"},
		{"s", "选择音乐源：排行选平台，搜索选单源或全部"},
		{"r", "刷新当前列表"},
		{"g / G", "跳到首行 / 末行；详情页里翻歌词"},
		{"e", "查看播放失败原因"},
		{"ctrl+l", "清屏重绘（画面有残影时用）"},
		{"鼠标", "点标签切页 · 点行选中 · 双击进详情 · 滚轮滚动 · 点/拖进度条跳转"},
		{"? / esc", "打开 / 关闭帮助"},
		{"q, ctrl+c", "退出播放器"},
	}

	keyW := 16
	if w < 60 {
		keyW = 8
	}
	lines := []string{"快捷键"}
	for _, entry := range entries {
		lines = append(lines, padRight(entry[0], keyW)+" "+entry[1])
	}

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
	// lipgloss 的 Width 含 Padding，需额外加左右内边距（2+2）。
	return styleHelpBox.Width(width + 4).Render(strings.Join(body, "\n"))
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
