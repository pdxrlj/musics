package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/store"
)

// discoverPane 是「推荐」页的状态：分类 → 歌单 → 歌曲三栏逐级展开。
type discoverPane struct {
	srcIdx int

	cats        []model.PlaylistCategory
	catSel      int
	catOff      int // 分类面板显示行（含分组标题）的滚动偏移
	catsLoading bool
	catsLoaded  bool
	catErr      string

	catName      string           // 当前分类名
	allPlaylists []model.Playlist // 当前分类的原始歌单（不含置顶收藏、未过滤）
	playlists    []model.Playlist // 当前展示：收藏置顶 + 分类歌单，已按过滤词筛选
	plSel        int
	plOff        int
	plLoading    bool
	plErr        string
	plCatID      string

	songs        songList
	songsFor     string
	songsSrc     string // 当前歌曲列表所属来源：置顶歌单可能来自别的平台
	songsName    string
	songsLoading bool
	songsErr     string

	focus int // 0=分类 1=歌单 2=歌曲
}

// discoverPlaylistLimit 是每个分类一次拉取的歌单数上限。
const discoverPlaylistLimit = 24

// discoverCardBodyH 是胶囊卡片内的内容行数（缩略图 3 行、右侧 3 行文字），
// 上下再加两行圆角实线边框，整张卡片共 discoverCardH 行。
const (
	discoverCardBodyH = 3
	discoverCardH     = discoverCardBodyH + 2
)

// discoverGeom 记录推荐页各栏在整屏里的命中区（渲染时填充）。
type discoverGeom struct {
	catX0, catX1, catY0 int
	catStart, catN      int
	catRowIdx           []int // 显示行 → 分类下标（-1 表示分组标题）

	plX0, plX1, plY0 int
	plCardH          int
	plStart, plN     int

	songsX0, songsX1, songsY0 int
	songsStart, songsN        int
}

// discoverCols 按主内容区宽度给出推荐页的栏宽。
// 宽屏三栏（分类 / 歌单 / 歌曲），窄屏两栏（分类 + 歌单或歌曲）。
func (a *App) discoverCols(w int) (leftW, midW, rightW int, wide bool) {
	if w >= 92 {
		leftW = clampInt(w*21/100, 18, 24)
		midW = clampInt(w*31/100, 28, 38)
		rightW = w - leftW - midW
		return leftW, midW, rightW, true
	}
	leftW = clampInt(w*26/100, 15, 22)
	rightW = w - leftW
	return leftW, leftW, rightW, false
}

func (a *App) discoverCatRows() int {
	return maxInt(a.mainHeight()-3, 1)
}

func (a *App) discoverCardRows() int {
	return maxInt((a.mainHeight()-3)/discoverCardH, 1)
}

func (a *App) discoverSongRows() int {
	return maxInt(a.mainHeight()-4, 1)
}

// groupCategories 把接口返回的推荐分类按分组连续重排：分组按首次出现顺序、组内保持原顺序。
// 左栏按分组连续展示，而接口返回的分类在分组之间是交错的；重排后切片下标顺序与
// 左栏展示顺序一致，j/k 与上下键逐项移动时不会在屏幕上跨分组乱跳。
func groupCategories(cats []model.PlaylistCategory) []model.PlaylistCategory {
	order := make([]string, 0, 8)
	groups := map[string][]model.PlaylistCategory{}
	for _, cat := range cats {
		g := strings.TrimSpace(cat.Group)
		if g == "" {
			g = "分类"
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], cat)
	}
	out := make([]model.PlaylistCategory, 0, len(cats))
	for _, g := range order {
		out = append(out, groups[g]...)
	}
	return out
}

// buildCatRows 把推荐分类按 Group 分组展开成显示行。
func buildCatRows(cats []model.PlaylistCategory) []rankRow {
	order := make([]string, 0, 6)
	groups := map[string][]int{}
	for i, cat := range cats {
		g := strings.TrimSpace(cat.Group)
		if g == "" {
			g = "分类"
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], i)
	}
	rows := make([]rankRow, 0, len(cats)+len(order))
	for _, g := range order {
		rows = append(rows, rankRow{header: g, idx: -1})
		for _, idx := range groups[g] {
			rows = append(rows, rankRow{idx: idx})
		}
	}
	return rows
}

// ---- 渲染 ----

func (a *App) viewDiscover(w, h int) string {
	lines := make([]string, 0, h)
	lines = append(lines, a.viewDiscoverHeader(w))
	body := h - 1
	if body < 4 {
		return strings.Join(lines, "\n")
	}
	leftW, midW, rightW, wide := a.discoverCols(w)
	ox, _ := a.mainOrigin()

	left := panelLines("分类", "", a.renderDiscoverCats(ox+1, leftW-2, body-2), leftW, body, a.discover.focus == 0)
	var right []string
	if wide {
		mid := panelLines("歌单", a.discoverPlaylistPanelRight(midW),
			a.renderDiscoverPlaylists(ox+leftW+1, midW-2, body-2), midW, body, a.discover.focus == 1)
		songs := panelLines(a.discoverSongsTitle(), strconv.Itoa(a.discover.songs.Len())+" 首",
			a.renderDiscoverSongs(ox+leftW+midW+1, rightW-2, body-2), rightW, body, a.discover.focus == 2)
		right = joinPanels(mid, midW, songs)
	} else if a.discover.focus == 2 {
		right = panelLines(a.discoverSongsTitle(), strconv.Itoa(a.discover.songs.Len())+" 首",
			a.renderDiscoverSongs(ox+leftW+1, rightW-2, body-2), rightW, body, true)
	} else {
		right = panelLines("歌单", a.discoverPlaylistPanelRight(rightW),
			a.renderDiscoverPlaylists(ox+leftW+1, rightW-2, body-2), rightW, body, a.discover.focus == 1)
	}
	for i := 0; i < body; i++ {
		lines = append(lines, left[i]+right[i])
	}
	return strings.Join(lines, "\n")
}

// joinPanels 把两个等高的面板行并排拼起来。
func joinPanels(left []string, leftW int, right []string) []string {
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
		out = append(out, padStyled(l, leftW)+r)
	}
	return out
}

// viewDiscoverHeader 渲染推荐页页头：来源、位置与当前分类。
func (a *App) viewDiscoverHeader(w int) string {
	d := &a.discover
	srcName, srcPos := "", ""
	if d.srcIdx >= 0 && d.srcIdx < len(a.discoverSources) {
		src := a.discoverSources[d.srcIdx]
		srcName = src.Name
		srcPos = strconv.Itoa(d.srcIdx+1) + "/" + strconv.Itoa(len(a.discoverSources))
	}
	sub := srcName + " · " + srcPos
	if d.catName != "" {
		sub += " · " + d.catName
	}
	right := styleFaint.Render("s 换源 · r 刷新") + " "
	return a.viewPageHeader("推荐", sub, right, w)
}

func (a *App) discoverSongsTitle() string {
	if name := strings.TrimSpace(a.discover.songsName); name != "" {
		return truncate(name, 18)
	}
	return "歌曲"
}

func (a *App) renderDiscoverCats(x0, innerW, bodyH int) []string {
	d := &a.discover
	rows := buildCatRows(d.cats)
	_, oy := a.mainOrigin()
	a.discoverGeom.catX0, a.discoverGeom.catX1 = x0, x0+innerW-1
	a.discoverGeom.catY0 = oy + 2
	a.discoverGeom.catRowIdx = nil
	a.discoverGeom.catN = 0

	if len(rows) == 0 {
		msg := "正在加载推荐分类 ..."
		if !d.catsLoading && d.catErr != "" {
			msg = "加载失败：" + d.catErr
		}
		return fillBody([]string{styleFaint.Render(truncate(msg, innerW))}, bodyH)
	}

	selRow := 0
	for i, r := range rows {
		if r.idx == d.catSel {
			selRow = i
			break
		}
	}
	start, end := windowForRow(selRow, &d.catOff, len(rows), bodyH)
	a.discoverGeom.catStart = start

	out := make([]string, 0, bodyH)
	for i := start; i < end; i++ {
		r := rows[i]
		a.discoverGeom.catRowIdx = append(a.discoverGeom.catRowIdx, r.idx)
		if r.header != "" {
			out = append(out, renderRankGroupRow(r.header, innerW))
			continue
		}
		out = append(out, renderCatRow(d.cats[r.idx], innerW, r.idx == d.catSel, d.focus == 0))
	}
	a.discoverGeom.catN = len(a.discoverGeom.catRowIdx)
	return fillBody(out, bodyH)
}

// renderCatRow 渲染一个推荐分类：选中行带强调竖条与底色。
func renderCatRow(cat model.PlaylistCategory, width int, selected, focused bool) string {
	label := cat.Name
	if selected {
		innerW := width - 1
		inner := padRight(" "+truncate(label, innerW-1), innerW)
		if focused {
			return styleAccent.Render("▌") + styleSelected.Render(inner)
		}
		return styleAccent.Render("▌") +
			lipgloss.NewStyle().Background(colorSelect).Foreground(colorAccent).Render(inner)
	}
	return padStyled(" "+styleText.Render(truncate(label, width-2))+" ", width)
}

func (a *App) renderDiscoverPlaylists(x0, innerW, bodyH int) []string {
	d := &a.discover
	_, oy := a.mainOrigin()
	cards := maxInt(bodyH/discoverCardH, 1)
	start, end := scrollWindow(&d.plSel, &d.plOff, len(d.playlists), cards)
	a.discoverGeom.plX0, a.discoverGeom.plX1 = x0, x0+innerW-1
	a.discoverGeom.plY0 = oy + 2
	a.discoverGeom.plCardH = discoverCardH
	a.discoverGeom.plStart, a.discoverGeom.plN = start, end-start

	if len(d.playlists) == 0 {
		msg := "选一个分类看看推荐歌单"
		switch {
		case d.plLoading:
			msg = "正在加载推荐歌单 ..."
		case d.plErr != "":
			msg = "加载失败：" + d.plErr
		case strings.TrimSpace(a.plFilterInput.Value()) != "":
			msg = "没有匹配「" + strings.TrimSpace(a.plFilterInput.Value()) + "」的歌单，按 esc 清空过滤"
		}
		return fillBody([]string{styleFaint.Render(truncate(msg, innerW))}, bodyH)
	}
	out := make([]string, 0, bodyH)
	for i := start; i < end; i++ {
		out = append(out, a.renderPlaylistCard(d.playlists[i], innerW, i == d.plSel, d.focus == 1)...)
	}
	return fillBody(out, bodyH)
}

// playlistCoverKey 返回歌单封面在封面缓存里的键。
func playlistCoverKey(pl model.Playlist) string {
	return "pl:" + pl.Source + ":" + pl.ID
}

// renderPlaylistCard 把一张歌单渲染成圆角胶囊卡片：上 / 下是淡色实线边框，
// 中间 3 行是左侧方形缩略图 + 右侧名称 / 元信息 / 单行简介。被选中时边框变强调色、
// 内容铺上选中底色；收藏的歌单在名称前带 ★。
func (a *App) renderPlaylistCard(pl model.Playlist, width int, selected, focused bool) []string {
	name := strings.TrimSpace(pl.Name)
	if name == "" {
		name = "未命名歌单"
	}
	if a.playlistFavSet[playlistFavKey(pl)] {
		name = "★ " + name
	}
	meta := ""
	if pl.TrackCount > 0 {
		meta = strconv.Itoa(pl.TrackCount) + " 首"
	}
	if creator := strings.TrimSpace(pl.Creator); creator != "" {
		if meta != "" {
			meta += " · "
		}
		meta += creator
	}
	if meta == "" {
		meta = "推荐歌单"
	}
	desc := strings.TrimSpace(pl.Description)
	if desc == "" {
		desc = "来自推荐页的精选歌单"
	}
	if width < 18 {
		width = 18
	}

	thumbW := 6
	if width < 26 {
		thumbW = 4
	}
	thumb := a.thumb(playlistCoverKey(pl), pl.Source, thumbW, discoverCardBodyH)
	textW := maxInt(width-thumbW-5, 4)

	descLine := ""
	if lines := wrapText(desc, textW, 1); len(lines) > 0 {
		descLine = lines[0]
	}
	lines := []string{
		padRight(name, textW),
		padRight(meta, textW),
		padRight(descLine, textW),
	}

	bg := colorSelect
	nameFg := colorText
	metaFg := colorMuted
	descFg := colorFaint
	bold := false
	borderStyle := styleBorder
	if selected {
		nameFg, metaFg, descFg = colorAccent, colorSelSub, colorSelSub
		borderStyle = styleBorderHi
		if focused {
			nameFg, bold = colorSelText, true
			borderStyle = styleAccent
		}
	}

	out := make([]string, 0, discoverCardH)
	edge := strings.Repeat("─", width-2)
	out = append(out, borderStyle.Render("╭"+edge+"╮"))
	blank := " "
	edgeCell := borderStyle.Render("│")
	if selected {
		blank = paint(" ", colorText, false, bg, true)
	}
	for i := 0; i < discoverCardBodyH; i++ {
		fg := descFg
		switch i {
		case 0:
			fg = nameFg
		case 1:
			fg = metaFg
		}
		right := paint(lines[i], fg, bold && i == 0, bg, selected)
		row := edgeCell + blank + thumb[i] + blank + right + blank + borderStyle.Render("│")
		out = append(out, padStyled(row, width))
	}
	out = append(out, borderStyle.Render("╰"+edge+"╯"))
	return out
}

func (a *App) renderDiscoverSongs(x0, innerW, bodyH int) []string {
	d := &a.discover
	_, oy := a.mainOrigin()
	headerRows := 1 // 列头
	visible := maxInt(bodyH-headerRows, 1)
	start, end := d.songs.window(visible)
	a.discoverGeom.songsX0, a.discoverGeom.songsX1 = x0, x0+innerW-1
	a.discoverGeom.songsY0 = oy + 2 + headerRows
	a.discoverGeom.songsStart, a.discoverGeom.songsN = start, end-start

	out := []string{a.viewColumnHeader(innerW)}
	if d.songs.Len() == 0 {
		msg := "选一个歌单，回车加载歌曲"
		switch {
		case d.songsLoading:
			msg = "正在加载歌单歌曲 ..."
		case d.songsErr != "":
			msg = "加载失败：" + d.songsErr
		case d.plLoading:
			msg = "正在加载推荐歌单 ..."
		}
		out = append(out, styleFaint.Render(truncate(msg, innerW)))
		return fillBody(out, bodyH)
	}
	out = append(out, a.renderList(&d.songs, innerW, visible, "", false)...)
	return fillBody(out, bodyH)
}

// ---- 按键 ----

// discoverMove 在当前聚焦栏内移动光标，并触发相应的异步加载。
func (a *App) discoverMove(delta int) tea.Cmd {
	d := &a.discover
	switch d.focus {
	case 0:
		if len(d.cats) == 0 {
			return nil
		}
		next := clampInt(d.catSel+delta, 0, len(d.cats)-1)
		if next == d.catSel {
			return nil
		}
		d.catSel = next
		return a.loadDiscoverPlaylistsCmd()
	case 1:
		if len(d.playlists) == 0 {
			return nil
		}
		next := clampInt(d.plSel+delta, 0, len(d.playlists)-1)
		if next == d.plSel {
			return nil
		}
		d.plSel = next
		scrollWindow(&d.plSel, &d.plOff, len(d.playlists), a.discoverCardRows())
		return a.loadDiscoverSongsCmd(d.playlists[next])
	default:
		d.songs.Move(delta, a.discoverSongRows())
		return nil
	}
}

// discoverMoveFocus 在 分类 / 歌单 / 歌曲 三栏间移动焦点。
func (a *App) discoverMoveFocus(dir int) tea.Cmd {
	d := &a.discover
	next := clampInt(d.focus+dir, 0, 2)
	if next == d.focus {
		return nil
	}
	d.focus = next
	if next == 2 && len(d.playlists) > 0 {
		pl := d.playlists[clampInt(d.plSel, 0, len(d.playlists)-1)]
		if !a.discoverSongsLoadedFor(pl) && !d.songsLoading {
			return a.loadDiscoverSongsCmd(pl)
		}
		if !d.songsLoading {
			// 进入歌单歌曲栏：把该歌单设为播放队列，当前歌播完接着播歌单里的歌。
			a.adoptQueue(&d.songs)
		}
	}
	return nil
}

// discoverEnter 处理推荐页的回车：逐栏深入，最后一栏播放。
func (a *App) discoverEnter() tea.Cmd {
	d := &a.discover
	switch d.focus {
	case 0:
		if len(d.cats) == 0 {
			return nil
		}
		if len(d.playlists) == 0 && !d.plLoading {
			return a.loadDiscoverPlaylistsCmd()
		}
		d.focus = 1
		return nil
	case 1:
		if len(d.playlists) == 0 {
			return nil
		}
		d.focus = 2
		pl := d.playlists[clampInt(d.plSel, 0, len(d.playlists)-1)]
		if !a.discoverSongsLoadedFor(pl) && !d.songsLoading {
			return a.loadDiscoverSongsCmd(pl)
		}
		if !d.songsLoading {
			// 进入歌单歌曲栏：把该歌单设为播放队列，当前歌播完接着播歌单里的歌。
			a.adoptQueue(&d.songs)
		}
		return nil
	default:
		return a.playSelection(false)
	}
}

// ---- 异步加载 ----

func (a *App) discoverSource() *catalog.Source {
	if len(a.discoverSources) == 0 {
		return nil
	}
	idx := clampInt(a.discover.srcIdx, 0, len(a.discoverSources)-1)
	return a.discoverSources[idx]
}

func (a *App) loadDiscoverCatsCmd() tea.Cmd {
	src := a.discoverSource()
	if src == nil {
		a.setNotice("当前没有支持推荐歌单的音乐源")
		return nil
	}
	a.discover.catsLoading = true
	a.discover.catErr = ""
	return func() tea.Msg {
		cats, err := a.cat.DiscoverCategories(context.Background(), src.ID)
		return discoverCatsMsg{sourceID: src.ID, cats: cats, err: err}
	}
}

func (a *App) loadDiscoverPlaylistsCmd() tea.Cmd {
	src := a.discoverSource()
	d := &a.discover
	if src == nil || len(d.cats) == 0 {
		return nil
	}
	cat := d.cats[clampInt(d.catSel, 0, len(d.cats)-1)]
	d.plLoading = true
	d.plErr = ""
	d.plCatID = cat.ID
	d.catName = cat.Name
	a.clearPlaylistFilter()
	d.allPlaylists = nil
	d.playlists = nil
	d.plSel, d.plOff = 0, 0
	d.songs.Clear()
	d.songsFor, d.songsSrc, d.songsName, d.songsErr = "", "", "", ""
	d.songsLoading = false
	return func() tea.Msg {
		lists, err := a.cat.CategoryPlaylists(context.Background(), src.ID, cat.ID, discoverPlaylistLimit)
		return discoverPlaylistsMsg{sourceID: src.ID, catID: cat.ID, catName: cat.Name, playlists: lists, err: err}
	}
}

func (a *App) loadDiscoverSongsCmd(pl model.Playlist) tea.Cmd {
	d := &a.discover
	srcID := strings.TrimSpace(pl.Source)
	if srcID == "" {
		if src := a.discoverSource(); src != nil {
			srcID = src.ID
		}
	}
	if srcID == "" {
		return nil
	}
	d.songsLoading = true
	d.songsErr = ""
	d.songsFor = pl.ID
	d.songsSrc = srcID
	d.songsName = pl.Name
	d.songs.Clear()
	return func() tea.Msg {
		songs, err := a.cat.PlaylistSongs(context.Background(), srcID, pl.ID, 120)
		return discoverSongsMsg{sourceID: srcID, playlistID: pl.ID, playlistName: pl.Name, songs: songs, err: err}
	}
}

func (a *App) onDiscoverCats(msg discoverCatsMsg) (tea.Model, tea.Cmd) {
	src := a.discoverSource()
	if src == nil || msg.sourceID != src.ID {
		return a, nil
	}
	d := &a.discover
	d.catsLoading = false
	d.catsLoaded = true
	if msg.err != nil {
		d.catErr = msg.err.Error()
		a.setNotice("推荐分类加载失败: " + msg.err.Error())
		return a, nil
	}
	// 接口返回的分类按分组是交错的，先按展示顺序重排，避免 catSel+1 跳到其它分组。
	d.cats = groupCategories(msg.cats)
	d.catSel, d.catOff = 0, 0
	d.focus = 0
	if len(msg.cats) == 0 {
		a.setNotice("该来源暂时没有推荐分类")
		return a, nil
	}
	return a, a.loadDiscoverPlaylistsCmd()
}

func (a *App) onDiscoverPlaylists(msg discoverPlaylistsMsg) (tea.Model, tea.Cmd) {
	src := a.discoverSource()
	d := &a.discover
	if src == nil || msg.sourceID != src.ID || msg.catID != d.plCatID {
		return a, nil
	}
	d.plLoading = false
	if msg.err != nil {
		d.plErr = msg.err.Error()
		a.setNotice("推荐歌单加载失败: " + msg.err.Error())
		return a, nil
	}
	d.allPlaylists = msg.playlists
	d.plSel, d.plOff = 0, 0
	a.rebuildDiscoverPlaylists("")
	if len(d.playlists) == 0 {
		return a, nil
	}
	// 先记下全部歌单的封面地址：预取只拉前几张，其余等滚动到可见时由 tick 补拉。
	for _, pl := range d.playlists {
		a.rememberCoverURL(playlistCoverKey(pl), strings.TrimSpace(pl.Cover))
	}
	// 预取按展示顺序（置顶在前）；无收藏时与 msg.playlists 同序。
	return a, tea.Batch(a.loadDiscoverSongsCmd(d.playlists[0]), a.prefetchPlaylistCoversCmd(d.playlists))
}

// prefetchPlaylistCoversCmd 并行预取前若干张歌单封面，卡片缩略图会逐步亮起来。
func (a *App) prefetchPlaylistCoversCmd(pls []model.Playlist) tea.Cmd {
	if a.coverOff || a.imgProto == imgOff {
		return nil
	}
	cmds := make([]tea.Cmd, 0, 8)
	for i, pl := range pls {
		if i >= 8 {
			break
		}
		if strings.TrimSpace(pl.Cover) == "" {
			continue
		}
		if cmd := a.loadURLCoverCmd(pl.Cover, playlistCoverKey(pl)); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

func (a *App) onDiscoverSongs(msg discoverSongsMsg) (tea.Model, tea.Cmd) {
	src := a.discoverSource()
	d := &a.discover
	if msg.playlistID != d.songsFor {
		return a, nil
	}
	if msg.sourceID != d.songsSrc && (src == nil || msg.sourceID != src.ID) {
		return a, nil
	}
	d.songsLoading = false
	if msg.err != nil {
		d.songsErr = msg.err.Error()
		return a, nil
	}
	d.songs.Set(msg.songs)
	d.songsErr = ""
	// 已经进入该歌单（歌曲栏聚焦）时，把它设为播放队列，当前歌播完接着播歌单里的歌。
	if a.tab == TabDiscover && d.focus == 2 {
		a.adoptQueue(&d.songs)
	}
	return a, nil
}

// ---- 鼠标 ----

// handleDiscoverMouse 处理推荐页三栏的点击（命中区由渲染时登记）。
func (a *App) handleDiscoverMouse(cx, cy int) (tea.Model, tea.Cmd) {
	g := a.discoverGeom
	d := &a.discover
	if a.plFilterFocus {
		a.plFilterFocus = false
		a.plFilterInput.Blur()
	}

	switch {
	case g.catN > 0 && cx >= g.catX0 && cx <= g.catX1 && cy >= g.catY0 && cy < g.catY0+g.catN:
		row := cy - g.catY0
		if row < 0 || row >= len(g.catRowIdx) {
			return a, nil
		}
		idx := g.catRowIdx[row]
		if idx < 0 || idx >= len(d.cats) {
			return a, nil
		}
		d.focus = 0
		if idx == d.catSel {
			return a, nil
		}
		d.catSel = idx
		return a, a.loadDiscoverPlaylistsCmd()

	case g.plN > 0 && g.plCardH > 0 && cx >= g.plX0 && cx <= g.plX1 && cy >= g.plY0 && cy < g.plY0+g.plN*g.plCardH:
		idx := g.plStart + (cy-g.plY0)/g.plCardH
		if idx < 0 || idx >= len(d.playlists) {
			return a, nil
		}
		if idx == d.plSel && d.focus == 1 {
			return a, a.discoverEnter()
		}
		d.focus = 1
		d.plSel = idx
		return a, a.loadDiscoverSongsCmd(d.playlists[idx])

	case g.songsN > 0 && cx >= g.songsX0 && cx <= g.songsX1 && cy >= g.songsY0 && cy < g.songsY0+g.songsN:
		idx := g.songsStart + (cy - g.songsY0)
		if idx < 0 || idx >= d.songs.Len() {
			return a, nil
		}
		d.focus = 2
		d.songs.MoveTo(idx, a.discoverSongRows())
		// 点进歌单里的歌曲列表：把该歌单设为播放队列。
		a.adoptQueue(&d.songs)
		now := time.Now()
		double := now.Sub(a.mouse.lastAt) < doubleClickWindow && a.mouse.lastRow == idx
		a.mouse.lastAt, a.mouse.lastRow = now, idx
		if double {
			return a, a.openDetailCmd()
		}
	}
	return a, nil
}

// ---- 歌单过滤 / 收藏置顶 ----

// playlistFavKey 返回歌单收藏键（平台 + 歌单 ID，与本地存储一致）。
func playlistFavKey(pl model.Playlist) string { return store.PlaylistKey(pl) }

// initPlaylistFilter 初始化推荐页歌单栏的过滤输入框。
func (a *App) initPlaylistFilter() {
	a.plFilterInput = textinput.New()
	a.plFilterInput.Prompt = ""
	a.plFilterInput.Placeholder = "过滤歌单…"
	a.plFilterInput.CharLimit = 40
	a.plFilterInput.SetWidth(16)
}

// playlistMatchesFilter 判断歌单是否匹配过滤词：空格分隔的多个词必须全部命中
// （歌单名 / 作者 / 简介，忽略大小写）。
func playlistMatchesFilter(pl model.Playlist, query string) bool {
	hay := strings.ToLower(pl.Name + "\n" + pl.Creator + "\n" + pl.Description)
	for _, tok := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(hay, tok) {
			return false
		}
	}
	return true
}

// selectedDiscoverPlaylist 返回歌单栏当前选中的歌单。
func (a *App) selectedDiscoverPlaylist() (model.Playlist, bool) {
	d := &a.discover
	if d.plSel < 0 || d.plSel >= len(d.playlists) {
		return model.Playlist{}, false
	}
	return d.playlists[d.plSel], true
}

// rebuildDiscoverPlaylists 重算歌单栏的展示列表：收藏置顶（全局，最近收藏在前）、
// 当前分类歌单（与置顶重复的跳过），最后应用过滤词并尽量保持选中项。
func (a *App) rebuildDiscoverPlaylists(keepKey string) {
	d := &a.discover
	merged := make([]model.Playlist, 0, len(a.playlistFavs)+len(d.allPlaylists))
	seen := make(map[string]bool, cap(merged))
	for _, pl := range a.playlistFavs {
		k := playlistFavKey(pl)
		if strings.TrimSpace(pl.ID) == "" || seen[k] {
			continue
		}
		seen[k] = true
		merged = append(merged, pl)
	}
	for _, pl := range d.allPlaylists {
		k := playlistFavKey(pl)
		if seen[k] {
			continue
		}
		seen[k] = true
		merged = append(merged, pl)
	}
	if q := strings.TrimSpace(a.plFilterInput.Value()); q != "" {
		filtered := make([]model.Playlist, 0, len(merged))
		for _, pl := range merged {
			if playlistMatchesFilter(pl, q) {
				filtered = append(filtered, pl)
			}
		}
		merged = filtered
	}
	d.playlists = merged
	sel := 0
	if keepKey != "" {
		for i, pl := range merged {
			if playlistFavKey(pl) == keepKey {
				sel = i
				break
			}
		}
	}
	d.plSel = clampInt(sel, 0, maxInt(len(merged)-1, 0))
	d.plOff = 0
	scrollWindow(&d.plSel, &d.plOff, len(merged), a.discoverCardRows())
}

// clearPlaylistFilter 清空并退出歌单过滤（切换分类 / 来源、刷新时调用）。
func (a *App) clearPlaylistFilter() {
	a.plFilterFocus = false
	a.plFilterInput.SetValue("")
	a.plFilterInput.Blur()
}

// openPlaylistFilter 进入歌单过滤输入（推荐页歌单栏按 /）。
func (a *App) openPlaylistFilter() tea.Cmd {
	a.plFilterFocus = true
	return a.plFilterInput.Focus()
}

// applyPlaylistFilter 在输入变化后重算展示列表，保持原选中歌单。
func (a *App) applyPlaylistFilter() {
	keep := ""
	if pl, ok := a.selectedDiscoverPlaylist(); ok {
		keep = playlistFavKey(pl)
	}
	a.rebuildDiscoverPlaylists(keep)
}

// handlePlaylistFilterKey 处理歌单过滤输入框聚焦时的按键。
func (a *App) handlePlaylistFilterKey(key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		// 有过滤词时先清空退出；本来就是空的则直接退出输入。
		hadQuery := strings.TrimSpace(a.plFilterInput.Value()) != ""
		a.plFilterFocus = false
		a.plFilterInput.Blur()
		if hadQuery {
			// 尽量保留当前选中的歌单；它若不在当前分类里则回到第一项。
			keep := ""
			if pl, ok := a.selectedDiscoverPlaylist(); ok {
				keep = playlistFavKey(pl)
			}
			a.plFilterInput.SetValue("")
			a.rebuildDiscoverPlaylists(keep)
			return a, a.ensureDiscoverSongsForSelectionCmd()
		}
		return a, nil
	case "enter":
		a.plFilterFocus = false
		a.plFilterInput.Blur()
		if pl, ok := a.selectedDiscoverPlaylist(); ok {
			if !a.discoverSongsLoadedFor(pl) && !a.discover.songsLoading {
				return a, a.loadDiscoverSongsCmd(pl)
			}
		}
		return a, nil
	case "up", "down":
		// 上下键在过滤结果里选歌单；j/k 仍作为输入字符。
		delta := 1
		if key == "up" {
			delta = -1
		}
		return a, a.discoverMove(delta)
	}
	old := a.plFilterInput.Value()
	var cmd tea.Cmd
	a.plFilterInput, cmd = a.plFilterInput.Update(msg)
	if a.plFilterInput.Value() != old {
		a.applyPlaylistFilter()
	}
	return a, cmd
}

// discoverPlaylistPanelRight 返回歌单栏标题右侧的计数 / 过滤输入提示。
func (a *App) discoverPlaylistPanelRight(panelW int) string {
	d := &a.discover
	if a.plFilterFocus {
		a.plFilterInput.SetWidth(clampInt(panelW-22, 6, 16))
		return a.plFilterInput.View()
	}
	right := strconv.Itoa(len(d.playlists)) + " 个"
	if q := strings.TrimSpace(a.plFilterInput.Value()); q != "" {
		// 窄面板里优先保留过滤词，后面紧跟匹配条数。
		right = "筛选:" + q + " " + strconv.Itoa(len(d.playlists))
	} else if d.focus == 1 {
		right += " · / 筛选"
	}
	return truncate(right, maxInt(panelW-14, 4))
}

// discoverSongsLoadedFor 判断某歌单的歌曲是否已经加载（同 ID 还要看来源）。
func (a *App) discoverSongsLoadedFor(pl model.Playlist) bool {
	d := &a.discover
	if d.songsFor != pl.ID {
		return false
	}
	if d.songsSrc != "" && strings.TrimSpace(pl.Source) != "" && d.songsSrc != pl.Source {
		return false
	}
	return true
}

// togglePlaylistFavoriteCmd 收藏 / 取消收藏歌单栏当前选中的歌单；收藏的歌单置顶显示。
func (a *App) togglePlaylistFavoriteCmd() tea.Cmd {
	pl, ok := a.selectedDiscoverPlaylist()
	if !ok {
		a.setNotice("没有选中的歌单")
		return nil
	}
	if a.store == nil {
		a.setNotice("本地存储不可用，无法收藏歌单")
		return nil
	}
	key := playlistFavKey(pl)
	on, err := a.store.TogglePlaylistFavorite(pl)
	if err != nil {
		a.setNotice("收藏歌单失败: " + err.Error())
		return nil
	}
	if a.playlistFavSet == nil {
		a.playlistFavSet = map[string]bool{}
	}
	if on {
		a.playlistFavSet[key] = true
		next := make([]model.Playlist, 0, len(a.playlistFavs)+1)
		next = append(next, pl)
		for _, f := range a.playlistFavs {
			if playlistFavKey(f) != key {
				next = append(next, f)
			}
		}
		a.playlistFavs = next
		a.setNotice("已收藏并置顶：" + pl.Name + "（再按 f 取消）")
	} else {
		delete(a.playlistFavSet, key)
		next := make([]model.Playlist, 0, len(a.playlistFavs))
		for _, f := range a.playlistFavs {
			if playlistFavKey(f) != key {
				next = append(next, f)
			}
		}
		a.playlistFavs = next
		a.setNotice("已取消收藏歌单：" + pl.Name)
	}
	a.rebuildDiscoverPlaylists(key)
	// 取消置顶的跨来源歌单会从当前列表消失：把歌曲列表切到新的选中项。
	return a.ensureDiscoverSongsForSelectionCmd()
}

// ensureDiscoverSongsForSelectionCmd 在当前选中的歌单尚未加载时发起加载。
func (a *App) ensureDiscoverSongsForSelectionCmd() tea.Cmd {
	pl, ok := a.selectedDiscoverPlaylist()
	if !ok {
		return nil
	}
	if !a.discoverSongsLoadedFor(pl) && !a.discover.songsLoading {
		return a.loadDiscoverSongsCmd(pl)
	}
	return nil
}
