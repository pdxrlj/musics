package ui

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
)

// rankHeaderHeight 按右栏可用行数给出榜单信息头高度；空间不足返回 0 不显示。
// 高度取偶数档位，保证封面块（宽 = 2×高 - 2）内部接近正方形。
// 最高 10 行：标题 + 元信息胶囊 + 简介 + TOP 3 刚好排满，不再占用半个屏幕。
func rankHeaderHeight(bodyH int) int {
	h := bodyH - 4 // 至少还要留空行 + 列头 + 一首歌
	switch {
	case h >= 10:
		return 10
	case h >= 8:
		return 8
	}
	return 0
}

// formatPlayCount 把播放量压成「1.2 亿」「34.5 万」这类短文本。
func formatPlayCount(n int64) string {
	switch {
	case n >= 100000000:
		return strconv.FormatFloat(float64(n)/1e8, 'f', 1, 64) + " 亿"
	case n >= 10000:
		return strconv.FormatFloat(float64(n)/1e4, 'f', 1, 64) + " 万"
	default:
		return strconv.FormatInt(n, 10)
	}
}

// chipHit 是排行页顶部来源胶囊的鼠标命中区（整屏坐标）。
type chipHit struct {
	x0, x1, y, idx int
}

// rankGeom 记录排行页本帧的鼠标命中区。
type rankGeom struct {
	chips      []chipHit
	listX0     int
	listX1     int
	listY0     int
	listStart  int
	listN      int
	listRowIdx []int // 显示行 → 榜单条目下标（-1 表示分组标题）
}

// rankRow 是榜单目录的一行显示：分组标题行或具体榜单。
type rankRow struct {
	header string
	idx    int // -1 表示分组标题
}

// groupRankEntries 把接口返回的榜单按分组连续重排：分组按首次出现顺序、组内保持原顺序。
// 接口返回的榜单在各分组之间是交错的，而左栏是按分组连续展示的；
// 重排后切片下标顺序与左栏展示顺序一致，j/k 与上下键逐项移动时不会在屏幕上乱跳。
func groupRankEntries(lists []model.TopList) []model.TopList {
	order := make([]string, 0, 8)
	groups := map[string][]model.TopList{}
	for _, tl := range lists {
		g := strings.TrimSpace(tl.Extra["group"])
		if g == "" {
			g = "榜单"
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], tl)
	}
	out := make([]model.TopList, 0, len(lists))
	for _, g := range order {
		out = append(out, groups[g]...)
	}
	return out
}

// buildRankRows 把榜单按 Extra["group"] 分组展开成显示行，保持首次出现的分组顺序。
func buildRankRows(lists []model.TopList) []rankRow {
	order := make([]string, 0, 8)
	groups := map[string][]int{}
	for i, tl := range lists {
		g := strings.TrimSpace(tl.Extra["group"])
		if g == "" {
			g = "榜单"
		}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], i)
	}
	rows := make([]rankRow, 0, len(lists)+len(order))
	for _, g := range order {
		rows = append(rows, rankRow{header: g, idx: -1})
		for _, idx := range groups[g] {
			rows = append(rows, rankRow{idx: idx})
		}
	}
	return rows
}

// rankLeftWidthFor 按主内容区宽度计算排行页左栏宽度。
func (a *App) rankLeftWidthFor(w int) int {
	left := clampInt(w*30/100, 24, 34)
	if w-left < 32 {
		left = maxInt(w-32, 16)
	}
	if left > w-14 {
		left = maxInt(w-14, 10)
	}
	return left
}

// rankLeftWidth 返回当前终端下排行页左栏宽度。
func (a *App) rankLeftWidth() int {
	return a.rankLeftWidthFor(a.width - a.sidebarWidth())
}

// rankScrollWindow 按当前选中的榜单条目修正左栏滚动偏移（分组标题行也占一行）。
func (a *App) rankScrollWindow() (int, int) {
	rows := buildRankRows(a.rank.lists)
	selRow := 0
	for i, r := range rows {
		if r.idx == a.rank.listSel {
			selRow = i
			break
		}
	}
	visible := maxInt(a.mainHeight()-3, 1)
	return windowForRow(selRow, &a.rank.listOff, len(rows), visible)
}

// windowForRow 调整滚动偏移，让 selRow 落在 [off, off+visible) 内。
func windowForRow(selRow int, off *int, total, visible int) (int, int) {
	if visible <= 0 || total == 0 {
		return 0, 0
	}
	if *off < 0 {
		*off = 0
	}
	if selRow < *off {
		*off = selRow
	}
	if selRow >= *off+visible {
		*off = selRow - visible + 1
	}
	if maxOff := maxInt(total-visible, 0); *off > maxOff {
		*off = maxOff
	}
	start := *off
	return start, minInt(start+visible, total)
}

// viewRank 渲染排行页：页头（来源胶囊）+ 左栏分组榜单 + 右栏榜单封面与歌曲。
func (a *App) viewRank(w, h int) string {
	lines := make([]string, 0, h)
	lines = append(lines, a.viewRankHeader(w))
	body := h - 1
	if body < 4 {
		return strings.Join(lines, "\n")
	}
	leftW := a.rankLeftWidthFor(w)
	rightW := w - leftW
	leftBody := a.renderRankListBody(leftW-2, body-2)
	rightBody := a.renderRankSongsBody(rightW-2, body-2)
	left := panelLines("榜单", strconv.Itoa(len(a.rank.lists))+" 个", leftBody, leftW, body, a.rank.focus == 0)
	right := panelLines(a.rankChartTitle(), strconv.Itoa(a.rank.songs.Len())+" 首", rightBody, rightW, body, a.rank.focus == 1)
	for i := 0; i < body; i++ {
		lines = append(lines, left[i]+right[i])
	}
	return strings.Join(lines, "\n")
}

// viewRankHeader 渲染排行页页头：左侧标题与来源位置，右侧可点击的来源胶囊。
func (a *App) viewRankHeader(w int) string {
	srcName, srcPos := "", ""
	if a.rank.srcIdx >= 0 && a.rank.srcIdx < len(a.rankSources) {
		srcName = a.rankSources[a.rank.srcIdx].Name
		srcPos = strconv.Itoa(a.rank.srcIdx+1) + "/" + strconv.Itoa(len(a.rankSources))
	}
	sub := srcName + " · " + srcPos + " · s 换源"
	left := " " + styleAccent.Render("▌") + " " + styleBold.Render("排行") +
		styleFaint.Render("  "+truncate(sub, maxInt(w/2, 10)))

	ox, oy := a.mainOrigin()
	chipsW := len(a.rankSources) * 7
	// 只有剩余空间放得下全部来源胶囊时才显示。
	if gap := w - styledWidth(left) - chipsW - 2; gap >= 0 {
		chips, hits := a.rankSourceChips(ox+w-chipsW-1, oy)
		a.rankGeom.chips = hits
		return padStyled(left+spaces(gap)+chips+" ", w)
	}
	return padStyled(left, w)
}

// rankSourceChips 渲染来源胶囊并返回屏幕命中区；x 为第一个胶囊的起始列。
func (a *App) rankSourceChips(x, y int) (string, []chipHit) {
	var sb strings.Builder
	hits := make([]chipHit, 0, len(a.rankSources))
	for i, src := range a.rankSources {
		var chip string
		if i == a.rank.srcIdx {
			// styleTabOn 自带左右各 1 列内边距，内容只给 4 列，总宽正好 6。
			chip = styleTabOn.Render(padRight(truncate(src.Badge, 4), 4))
		} else {
			chip = sourceTag(src.ID, src.Badge, 6)
		}
		hits = append(hits, chipHit{x0: x, x1: x + 5, y: y, idx: i})
		sb.WriteString(chip)
		sb.WriteString(" ")
		x += 7
	}
	return sb.String(), hits
}

// renderRankListBody 渲染左栏榜单目录：分组标题 + 榜单条目。
func (a *App) renderRankListBody(innerW, bodyH int) []string {
	if bodyH < 1 {
		bodyH = 1
	}
	if len(a.rank.lists) == 0 {
		msg := "正在加载榜单 ..."
		if !a.rank.loading {
			msg = " 该来源暂时没有榜单，按 s 换一个平台"
		}
		return fillBody([]string{styleFaint.Render(truncate(msg, innerW))}, bodyH)
	}
	rows := buildRankRows(a.rank.lists)
	selRow := 0
	for i, r := range rows {
		if r.idx == a.rank.listSel {
			selRow = i
			break
		}
	}
	start, end := windowForRow(selRow, &a.rank.listOff, len(rows), bodyH)

	ox, oy := a.mainOrigin()
	a.rankGeom.listX0 = ox + 1
	a.rankGeom.listX1 = ox + innerW
	a.rankGeom.listY0 = oy + 2
	a.rankGeom.listStart = start
	a.rankGeom.listN = end - start
	a.rankGeom.listRowIdx = make([]int, 0, end-start)

	out := make([]string, 0, bodyH)
	for i := start; i < end; i++ {
		r := rows[i]
		a.rankGeom.listRowIdx = append(a.rankGeom.listRowIdx, r.idx)
		if r.header != "" {
			out = append(out, renderRankGroupRow(r.header, innerW))
			continue
		}
		out = append(out, renderRankItemRow(a.rank.lists[r.idx], innerW, r.idx == a.rank.listSel, a.rank.focus == 0))
	}
	return fillBody(out, bodyH)
}

// renderRankGroupRow 渲染分组标题行：小标签 + 渐变细线，宽度恰为 width。
func renderRankGroupRow(group string, width int) string {
	label := " " + styleFaint.Render(group)
	used := styledWidth(label)
	rest := width - used - 1
	if rest < 1 {
		return padStyled(label, width)
	}
	return label + " " + gradientRule(rest, rgb{70, 76, 100}, rgbDim)
}

// renderRankItemRow 渲染一个榜单条目：名称 + 右侧曲目数/更新频率。
func renderRankItemRow(tl model.TopList, width int, selected, focused bool) string {
	meta := ""
	if tl.TrackCount > 0 {
		meta = strconv.Itoa(tl.TrackCount) + " 首"
	}
	if meta == "" && tl.UpdateFrequency != "" {
		meta = truncate(tl.UpdateFrequency, 6)
	}
	metaW := 0
	if meta != "" && width >= 22 {
		metaW = textWidth(meta) + 1
	}
	nameW := maxInt(width-2-metaW, 6)
	name := tl.Name

	if selected {
		innerW := width - 1
		left := padRight(" "+truncate(name, nameW), innerW-metaW)
		var row string
		if focused {
			row = styleSelected.Render(left)
			if metaW > 0 {
				row += lipglossBg(colorSelect, colorSelSub, padRight(meta, metaW))
			}
			return styleAccent.Render("▌") + row
		}
		row = lipglossBg(colorSelect, colorAccent, left)
		if metaW > 0 {
			row += lipglossBg(colorSelect, colorSelSub, padRight(meta, metaW))
		}
		return styleAccent.Render("▌") + row
	}
	row := " " + styleText.Render(padRight(truncate(name, nameW), nameW))
	if metaW > 0 {
		row += styleFaint.Render(padRight(meta, metaW))
	}
	return padStyled(row, width)
}

// lipglossBg 用指定前景/背景色渲染文本（内部小工具，避免重复 new style）。
func lipglossBg(bg, fg color.Color, s string) string {
	return lipgloss.NewStyle().Background(bg).Foreground(fg).Render(s)
}

func (a *App) rankSelectedEntry() (model.TopList, bool) {
	if a.rank.listSel < 0 || a.rank.listSel >= len(a.rank.lists) {
		return model.TopList{}, false
	}
	return a.rank.lists[a.rank.listSel], true
}

func (a *App) rankChartTitle() string {
	if entry, ok := a.rankSelectedEntry(); ok && entry.Name != "" {
		return entry.Name
	}
	if a.rank.listName != "" {
		return a.rank.listName
	}
	return "榜单歌曲"
}

// chartCoverKey 返回榜单封面在封面缓存里的键。
func chartCoverKey(tl model.TopList) string {
	return "chart:" + tl.Source + ":" + tl.ID
}

// rankChartHeader 渲染右栏顶部的榜单信息头：
// 左侧是按正方形比例放大的榜单封面（真图或字符封面），右侧依次是标题 + 来源胶囊、
// 元信息胶囊（更新频率 / 曲目数 / 播放量）、引用块样式的简介，以及空间允许时的前三预览。
func (a *App) rankChartHeader(entry model.TopList, src *catalog.Source, w, rows int) []string {
	if rows < 8 {
		return nil
	}
	srcID := entry.Source
	if srcID == "" && src != nil {
		srcID = src.ID
	}
	artW := artWidthFor(rows)
	if artW > w-26 {
		artW = maxInt(w-26, 9)
	}
	infoW := maxInt(w-artW-3, 12)

	title := strings.TrimSpace(entry.Name)
	if title == "" {
		title = "榜单"
	}

	// 第 1 行：标题 + 右对齐的来源胶囊。
	titleLine := styleAccent.Render(truncate(title, infoW))
	if src != nil && infoW >= 26 {
		pillW := minInt(textWidth(src.Badge)+2, 10)
		if gap := infoW - styledWidth(titleLine) - pillW; gap >= 2 {
			titleLine += spaces(gap) + sourceBadgePill(srcID, src.Badge, pillW)
		}
	}

	// 第 2 行：元信息胶囊。
	chips := make([]string, 0, 3)
	if entry.UpdateFrequency != "" {
		chips = append(chips, metaChip(entry.UpdateFrequency))
	} else if pub := entry.Extra["pub"]; pub != "" {
		chips = append(chips, metaChip(pub))
	}
	if entry.TrackCount > 0 {
		chips = append(chips, metaChip(strconv.Itoa(entry.TrackCount)+" 首"))
	}
	if entry.PlayCount > 0 {
		chips = append(chips, metaChip("播放 "+formatPlayCount(entry.PlayCount)))
	}

	info := make([]string, 0, rows)
	info = append(info, titleLine)
	if len(chips) > 0 {
		info = append(info, truncate(strings.Join(chips, " "), infoW))
	}
	info = append(info, "")

	// 简介：左侧一条竖线做成引用块，最多占 rows-9 行，给底部的前三预览留空间。
	desc := strings.TrimSpace(entry.Description)
	if entry.ID == hotListID {
		desc = "该平台当前热度最高的歌曲，实时反映最受欢迎的单曲。"
	}
	if desc == "" {
		desc = "暂无榜单简介"
	}
	for _, line := range wrapText(desc, maxInt(infoW-2, 8), maxInt(rows-9, 2)) {
		info = append(info, styleBorder.Render("│ ")+styleMuted.Render(line))
	}

	// 前三预览：贴底对齐，用金/银/铜色列出榜单前三首歌，填满封面右侧的留白。
	bottom := make([]string, 0, 5)
	songs := a.rank.songs.songs
	if len(songs) > 0 {
		bottom = append(bottom, "", styleFaint.Render("TOP 3"))
		for i := 0; i < 3 && i < len(songs); i++ {
			s := songs[i]
			rank := i + 1
			num := lipgloss.NewStyle().Foreground(medalColor(rank)).Bold(true).Render(" " + strconv.Itoa(rank))
			line := num + " " + styleText.Render(truncate(s.Title(), maxInt(infoW-16, 8)))
			if rem := infoW - styledWidth(line) - 3; rem >= 6 {
				line += styleFaint.Render(" · " + truncate(s.Singer(), rem-3))
			}
			bottom = append(bottom, truncate(line, infoW))
		}
	}
	if len(info)+len(bottom) > rows {
		bottom = bottom[:maxInt(rows-len(info), 0)]
	}
	for len(info) < rows-len(bottom) {
		info = append(info, "")
	}
	info = append(info, bottom...)
	if len(info) > rows {
		info = info[:rows]
	}

	art := a.artBlock(chartCoverKey(entry), srcID, artW, rows)
	out := make([]string, 0, rows)
	for i, row := range joinCover(info, art, 2) {
		if i >= rows {
			break
		}
		out = append(out, padStyled(row, w))
	}
	for len(out) < rows {
		out = append(out, "")
	}
	return out
}

// renderRankSongsBody 渲染右栏：榜单信息头 + 列头 + 歌曲列表。
func (a *App) renderRankSongsBody(innerW, bodyH int) []string {
	if bodyH < 1 {
		bodyH = 1
	}
	body := make([]string, 0, bodyH)
	if entry, ok := a.rankSelectedEntry(); ok {
		src, _ := a.cat.Source(entry.Source)
		if src == nil && a.rank.srcIdx < len(a.rankSources) {
			src = a.rankSources[a.rank.srcIdx]
		}
		headerRows := rankHeaderHeight(bodyH)
		if headerRows > 0 {
			body = append(body, a.rankChartHeader(entry, src, innerW, headerRows)...)
			body = append(body, "")
		}
	}
	body = append(body, a.viewColumnHeader(innerW))
	rows := maxInt(bodyH-len(body), 1)
	body = append(body, a.renderList(&a.rank.songs, innerW, rows, a.rankPlaceholder(), true)...)
	return fillBody(body, bodyH)
}

func (a *App) rankPlaceholder() string {
	switch {
	case a.rank.loading:
		return "加载中 ..."
	case len(a.rank.lists) == 0:
		return "正在拉取榜单，稍等一下；按 s 可换一个音乐平台"
	default:
		return "j/k 选榜单 · 右方向键或 enter 进入歌曲 · enter 播放 · s 换音乐源"
	}
}

// fillBody 把行数补齐/裁剪到 h 行。
func fillBody(lines []string, h int) []string {
	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return lines
}
