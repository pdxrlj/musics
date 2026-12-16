package ui

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// nowPane 是「正在播放」全屏页的状态。
type nowPane struct {
	open     bool
	song     catalog.Song
	loading  bool
	errMsg   string
	raw      string
	timeline []lyricCue
	offset   int // j/k 对歌词窗口的额外偏移
}

// lyricCue 是一条带时间戳的歌词。
type lyricCue struct {
	at   time.Duration
	text string
}

// lrcCue 匹配 [mm:ss]、[mm:ss.xx]、[mm:ss:xx] 形式的时间戳并捕获分段。
var lrcCue = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)

// lrcHead 只匹配行首的时间戳，用来区分「整句时间」与「逐字时间」。
var lrcHead = regexp.MustCompile(`^\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)

// lrcCredit 匹配作词、作曲等信息行。
var lrcCredit = regexp.MustCompile(`^(作词|作曲|编曲|词|曲|制作人|监制|出品|发行|录音|混音|母带|和声|吉他|贝斯|鼓|键盘|弦乐|文案|企划|统筹|OP|SP)\s*[:：]`)

// ---- 开关与按键 ----

// nowSong 返回播放页要展示的歌：优先当前播放，其次列表选中。
func (a *App) nowSong() (catalog.Song, bool) {
	if st := a.player.Status(); st.Song != nil {
		return *st.Song, true
	}
	return a.selectedSong()
}

// openNowPlaying 打开 / 关闭「正在播放」页。
func (a *App) openNowPlaying() tea.Cmd {
	if a.now.open {
		a.now.open = false
		return nil
	}
	song, ok := a.nowSong()
	if !ok {
		a.setNotice("还没有歌可以展示：先选中一首按 enter，或按 / 搜索")
		return nil
	}

	a.detail.open = false
	a.now = nowPane{open: true, song: song}
	if text, cached := a.lyricsCache[song.Key()]; cached {
		a.now.raw = text
		a.now.timeline = lyricTimeline(text)
		return a.loadCoverCmd(song)
	}
	a.now.loading = true
	return tea.Batch(a.loadLyricsCmd(song), a.loadCoverCmd(song))
}

// handleNowKey 处理播放页按键：播放控制照常可用，esc/v/q 返回。
func (a *App) handleNowKey(key string) tea.Cmd {
	switch key {
	case "esc", "v", "q", "backspace":
		a.now.open = false
	case "enter":
		a.now.offset = 0
		return a.startPlay(a.now.song)
	case " ", "space":
		a.player.Toggle()
	case "n":
		return a.playNext()
	case "p":
		return a.playPrev()
	case "[", "left", "h":
		a.seekBy(-5 * time.Second)
	case "]", "right", "l":
		a.seekBy(5 * time.Second)
	case "-", "_":
		a.changeVolume(-0.05)
	case "=", "+":
		a.changeVolume(0.05)
	case "f":
		return a.toggleFavoriteOf(a.now.song)
	case "a":
		size := a.queue.Append(a.now.song)
		a.setNotice("已加入队列：" + a.now.song.Title() + "（队列 " + strconv.Itoa(size) + " 首）")
	case "j", "down":
		a.now.offset++
	case "k", "up":
		a.now.offset--
	case "g", "home":
		a.now.offset = 0
	}
	return nil
}

// syncNowSong 让播放页跟上当前播放的歌，切歌时重置歌词并异步拉取。
func (a *App) syncNowSong(st media.Status) tea.Cmd {
	if !a.now.open || st.Song == nil || st.Song.Key() == a.now.song.Key() {
		return nil
	}
	a.now.song = *st.Song
	a.now.offset = 0
	a.now.errMsg = ""
	a.now.raw, a.now.timeline = "", nil

	if text, cached := a.lyricsCache[st.Song.Key()]; cached {
		a.now.raw = text
		a.now.timeline = lyricTimeline(text)
		return a.loadCoverCmd(*st.Song)
	}
	a.now.loading = true
	return tea.Batch(a.loadLyricsCmd(*st.Song), a.loadCoverCmd(*st.Song))
}

// ---- 渲染 ----

// nowStageH 按可用行数挑视觉区高度，太矮就不画。
func nowStageH(h int) int {
	switch {
	case h >= 26:
		return 12
	case h >= 22:
		return 10
	case h >= 20:
		return 8
	default:
		return 0
	}
}

// nowHueSeed 用来源与歌名稳地定一个初始色相，不同歌不同盘。
func nowHueSeed(song catalog.Song) float64 {
	var h uint32 = 2166136261
	for _, s := range []string{song.SourceID, song.ID, song.Name} {
		for i := 0; i < len(s); i++ {
			h = (h ^ uint32(s[i])) * 16777619
		}
	}
	return float64(h % 360)
}

// viewNowPlaying 渲染播放页：粒子视觉盘 / 高清封面 + 居中信息 + 可拖动进度条 + 跟随歌词。
func (a *App) viewNowPlaying(w, h int) string {
	st := a.status
	song := a.now.song
	if st.Song != nil {
		song = *st.Song
	}
	playing := st.State == media.StatePlaying
	ox, oy := a.mainOrigin()

	lines := make([]string, 0, h)
	lines = append(lines, a.nowHeader(song, w))

	// 窄屏或矮屏不放视觉区，行数留给进度与歌词。
	if w < 70 || h < 20 {
		lines = append(lines, a.nowCompactInfo(song, st, w)...)
	} else if a.hasCover(song.Key()) && nowStageH(h) > 0 {
		// 有高清封面：左侧封面块 + 右侧静态信息卡，整体居中。
		stageH := nowStageH(h)
		artW := artWidthFor(stageH)
		if artW > w-20 {
			artW = maxInt(w-20, 9)
		}
		infoW := minInt(maxInt(w-artW-6, 16), 48)
		art := a.artBlock(song.Key(), song.SourceID, artW, stageH)
		info := a.nowInfo(song, st, infoW, stageH)
		lead := maxInt((w-artW-2-infoW)/2, 0)
		for _, row := range joinCover(info, art, 2) {
			lines = append(lines, padStyled(spaces(lead)+row, w))
		}
		// 进度条、时间与播放状态每帧都在变，放在封面带下方：
		// 压在封面覆盖行里会让单元格绑定终端每帧重写整行、擦掉封面后重发，画面闪烁。
		barW := minInt(maxInt(w-8, 20), 72)
		lines = append(lines, nowCentered(nowBar(barW, playRatio(st), playing), w))
		a.nowBar = barHit{row: oy + len(lines) - 1, x0: ox + (w-barW)/2, x1: ox + (w+barW)/2}
		lines = append(lines, nowCentered(a.nowClockLine(barW, st), w))
		lines = append(lines, nowCentered(a.nowStateLine(barW, st), w))
		lines = append(lines, nowCentered(renderSpectrumBar(st.Spectrum, barW, playing), w))
	} else {
		stageH := nowStageH(h)
		if stageH > 0 {
			for _, row := range renderVisualStage(a.anim, w, stageH, playing, nowHueSeed(song)) {
				lines = append(lines, padStyled(row, w))
			}
		} else {
			lines = append(lines, spaces(w))
		}
		inner := maxInt(w-8, 24)
		lines = append(lines,
			nowCentered(styleTitlePill.Render(truncate(song.Title(), inner-6)), w),
			nowCentered(styleMuted.Render(truncate(song.Singer()+" · 「"+nowAlbum(song)+"」", inner)), w),
			spaces(w),
		)
		barW := minInt(maxInt(w-8, 20), 72)
		lines = append(lines, nowCentered(nowBar(barW, playRatio(st), playing), w))
		a.nowBar = barHit{row: oy + len(lines) - 1, x0: ox + (w-barW)/2, x1: ox + (w+barW)/2}
		lines = append(lines, nowCentered(a.nowClockLine(barW, st), w))
		lines = append(lines,
			padStyled(a.nowStateLine(w, st), w),
			nowCentered(renderSpectrumBar(st.Spectrum, barW, playing), w),
			padStyled(a.nowMetaLine(song, st, w), w),
		)
	}

	// 底部固定一条快捷键，空间不够时优先保留歌词。
	footer := ""
	reserved := 0
	if h-len(lines) >= 6 {
		footer = a.nowFooter(w)
		reserved = 1
	}
	if remain := h - len(lines) - reserved; remain >= 3 {
		lines = append(lines, a.nowRule(w), a.nowLyricTitle(w))
		lines = append(lines, a.nowLyricBody(w, remain-2, st.Position)...)
	}
	if footer != "" {
		lines = append(lines, footer)
	}

	for len(lines) < h {
		lines = append(lines, spaces(w))
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

// nowCentered 把一行内容按显示宽度居中，整行补满 w 列。
func nowCentered(s string, w int) string {
	cw := styledWidth(s)
	if cw >= w {
		return padStyled(s, w)
	}
	left := (w - cw) / 2
	return padStyled(spaces(left)+s, w)
}

// nowHeader 渲染顶栏：标题靠左、返回提示居中、音源与音质靠右。
func (a *App) nowHeader(song catalog.Song, w int) string {
	left := " " + styleSectionTitle.Render("正在播放")

	meta := song.Badge()
	if quality := song.QualityLabel(); quality != "" {
		meta += " · " + quality
	}
	if ext := strings.ToUpper(strings.TrimSpace(song.Ext)); ext != "" {
		meta += " " + ext
	}
	right := styleFaint.Render(truncate(meta, maxInt(w/3, 8)) + " ")

	out := left
	if gap := w - styledWidth(left) - styledWidth(right); gap > 0 {
		hint := styleFaint.Render("v / esc 返回")
		if hintW := styledWidth(hint); gap >= hintW+4 {
			pad := (gap - hintW) / 2
			out += spaces(pad) + hint + spaces(gap-pad-hintW)
		} else {
			out += spaces(gap)
		}
		out += right
	}
	return padStyled(out, w)
}

// nowRule 用一条细线把「当前曲目」与「歌词」两个区域分开。
func (a *App) nowRule(w int) string {
	return styleBarOff.Render(strings.Repeat("─", maxInt(w, 4)))
}

// nowAlbum 返回展示用的专辑名。
func nowAlbum(song catalog.Song) string {
	if album := strings.TrimSpace(song.Album); album != "" {
		return album
	}
	return "未知专辑"
}

// nowInfo 生成封面右侧的静态信息卡：歌名、来源、收藏与队列、下一首与换源提示。
// 进度条、时间与播放状态每帧都在变，统一画在封面带下方（见 viewNowPlaying），
// 避免动态行压在封面覆盖行里导致终端每帧重画整张封面而闪烁。
func (a *App) nowInfo(song catalog.Song, st media.Status, width, rows int) []string {
	meta := song.Badge() + " · " + song.DurationLabel()
	if q := song.QualityLabel(); q != "" {
		meta += " · " + q
	}
	if ext := strings.ToUpper(strings.TrimSpace(song.Ext)); ext != "" {
		meta += " " + ext
	}

	lines := []string{
		styleAccent.Render(truncate(song.Title(), width)),
		styleMuted.Render(truncate(song.Singer()+" · 「"+nowAlbum(song)+"」", width)),
		styleFaint.Render(truncate(meta, width)),
		"",
		a.nowMetaLine(song, st, width),
	}
	if next, ok := a.queueNext(); ok && rows >= 6 {
		lines = append(lines, styleFaint.Render(truncate("下一首  "+next.Title()+" · "+next.Singer(), width)))
	}
	if st.Swap != "" && rows >= 7 {
		lines = append(lines, styleFaint.Render(truncate("换源 "+st.Swap, width)))
	}

	for len(lines) < rows {
		lines = append(lines, "")
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return lines
}

// playRatio 返回当前播放进度比例，时长未知时按 0 处理。
func playRatio(st media.Status) float64 {
	if st.Duration <= 0 {
		return 0
	}
	return clampFloat(float64(st.Position)/float64(st.Duration), 0, 1)
}

// nowClockLine 是进度条下方的时间行：左边已播、右边总时长。
func (a *App) nowClockLine(w int, st media.Status) string {
	left, right := clock(st.Position), clock(st.Duration)
	if st.Duration <= 0 {
		right = "--:--"
	}
	gap := maxInt(w-textWidth(left)-textWidth(right), 1)
	return padStyled(styleMuted.Render(left)+spaces(gap)+styleMuted.Render(right), w)
}

// nowMetaLine 汇总收藏、排名、音量与队列这类次级信息。
func (a *App) nowMetaLine(song catalog.Song, st media.Status, w int) string {
	mark := "未收藏"
	if a.favorites[song.Key()] {
		mark = "已收藏"
	}
	if song.Rank > 0 {
		mark += " · 第 " + strconv.Itoa(song.Rank) + " 名"
	}
	text := mark + " · 音量 " + strconv.Itoa(int(st.Volume*100+0.5)) + "% · 队列 " + strconv.Itoa(a.queue.Len()) + " 首"
	return styleFaint.Render(truncate(text, w))
}

// nowCompactInfo 是不放封面时的信息区：歌名、歌手专辑、进度、状态。
func (a *App) nowCompactInfo(song catalog.Song, st media.Status, w int) []string {
	inner := maxInt(w-2, 8)
	lines := []string{
		padStyled(" "+styleAccent.Render(truncate(song.Title(), inner)), w),
		padStyled(" "+styleMuted.Render(truncate(song.Singer()+" · 「"+nowAlbum(song)+"」", inner)), w),
		padStyled(" "+nowBar(inner, playRatio(st), st.State == media.StatePlaying), w),
		padStyled(" "+a.nowClockLine(inner, st), w),
		padStyled(" "+a.nowStateLine(inner, st), w),
	}
	if st.Swap != "" {
		lines = append(lines, padStyled(" "+styleFaint.Render(truncate("换源 "+st.Swap, inner)), w))
	}
	return lines
}

// nowFooter 渲染页面底部的快捷键条，宽度不够时自动换成精简文案。
func (a *App) nowFooter(w int) string {
	left := " " + styleFaint.Render(a.nowFooterHint(w))
	right := styleFaint.Render("v / esc 返回 ")
	gap := w - styledWidth(left) - styledWidth(right)
	if gap < 1 {
		return padStyled(left, w)
	}
	return left + spaces(gap) + right
}

// nowFooterHint 按可用宽度选择快捷键文案。
func (a *App) nowFooterHint(w int) string {
	switch {
	case w >= 84:
		return "space 暂停 · n/p 切歌 · 左/右或 [/] ±5s · f 收藏 · a 队列 · 拖进度条跳转"
	case w >= 52:
		return "space 暂停 · n/p 切歌 · 左/右 [/] 快退快进"
	default:
		return "space 暂停 · n/p 切歌"
	}
}

// nowProgress 渲染一行进度：已播时间、进度条、总时长。
func (a *App) nowProgress(w int, st media.Status) string {
	left, right := clock(st.Position), clock(st.Duration)
	if st.Duration <= 0 {
		right = "--:--"
	}
	ratio := 0.0
	if st.Duration > 0 {
		ratio = clampFloat(float64(st.Position)/float64(st.Duration), 0, 1)
	}

	barW := w - textWidth(left) - textWidth(right) - 2
	if barW < 6 {
		// 宽度不够时只保留进度条。
		return nowBar(maxInt(w, 4), ratio, st.State == media.StatePlaying)
	}
	return padStyled(styleMuted.Render(left)+" "+nowBar(barW, ratio, st.State == media.StatePlaying)+" "+styleMuted.Render(right), w)
}

// nowBar 画一条 width 列宽的极光渐变进度条。
func nowBar(width int, ratio float64, playing bool) string {
	return gradientBar(width, ratio, playing)
}

// nowStateLine 渲染播放状态；播放中在右端显示百分比与电平条。
func (a *App) nowStateLine(w int, st media.Status) string {
	style, text := stylePlaying, "播放中"
	switch st.State {
	case media.StateIdle:
		style, text = styleFaint, "未播放 · enter 开始"
	case media.StateLoading:
		style, text = styleAccent, "加载中"
		if st.Message != "" {
			text += " · " + st.Message
		}
	case media.StatePaused:
		style, text = styleAccent, "已暂停 · space 继续"
	case media.StateFinished:
		style, text = styleMuted, "已播完 · n 下一首"
	case media.StateError:
		style, text = styleError, "播放失败："+st.Message
	}

	var right string
	switch st.State {
	case media.StatePlaying, media.StatePaused:
		var parts []string
		if st.Duration > 0 {
			pct := clampInt(int(float64(st.Position)/float64(st.Duration)*100+0.5), 0, 100)
			parts = append(parts, styleFaint.Render(strconv.Itoa(pct)+"%"))
		}
		right = strings.Join(parts, "  ")
	case media.StateError:
		right = styleFaint.Render("enter 重试 · e 详情")
	}

	rightW := styledWidth(right)
	left := style.Render(truncate(text, maxInt(w-rightW-1, 6)))
	if gap := w - styledWidth(left) - rightW; right != "" && gap > 0 {
		left += spaces(gap) + right
	}
	return padStyled(left, w)
}

// nowLyricTitle 渲染歌词区标题，右侧显示跟随状态。
func (a *App) nowLyricTitle(w int) string {
	left := " " + styleSectionTitle.Render("歌词")
	var right string
	switch {
	case a.now.loading:
		right = styleMuted.Render("加载中 …")
	case a.now.errMsg != "":
		right = styleError.Render(truncate(a.now.errMsg, maxInt(w/2, 10)))
	case strings.TrimSpace(a.now.raw) == "":
		right = styleMuted.Render("该来源没有提供歌词")
	case len(a.now.timeline) > 0:
		right = styleFaint.Render("跟随中 · j/k 微调 · g 归位")
	default:
		right = styleFaint.Render("无时间轴 · j/k 滚动")
	}
	if gap := w - styledWidth(left) - styledWidth(right) - 1; gap >= 2 {
		return left + spaces(gap) + right + " "
	}
	return padStyled(left, w)
}

// nowLyricBody 渲染歌词窗口：当前行带底色高亮，已唱过的行淡出。
func (a *App) nowLyricBody(w, rows int, pos time.Duration) []string {
	if rows <= 0 {
		return nil
	}
	texts, active := a.nowLyrics(pos)
	out := make([]string, 0, rows)
	if len(texts) == 0 {
		for i := 0; i < rows; i++ {
			out = append(out, spaces(w))
		}
		return out
	}

	stride := 1
	if rows >= 7 {
		stride = 2
	}
	visible := (rows + stride - 1) / stride
	if visible > len(texts) {
		visible = len(texts)
	}

	// 当前行尽量居中，顶部空间不足时上移。
	start := 0
	switch {
	case len(texts) <= visible:
		start = 0
	case active >= 0:
		start = clampInt(active-(visible-1)/2+a.now.offset, 0, len(texts)-visible)
	default:
		start = clampInt(a.now.offset, 0, len(texts)-visible)
	}

	height := visible*stride - (stride - 1)
	top := maxInt((rows-height)/2, 0)
	for i := 0; i < top && len(out) < rows; i++ {
		out = append(out, spaces(w))
	}
	for i := 0; i < visible && len(out) < rows; i++ {
		if i > 0 && stride > 1 && len(out) < rows {
			out = append(out, spaces(w))
		}
		if len(out) >= rows {
			break
		}
		out = append(out, a.nowLyricRow(texts[start+i], start+i, active, w))
	}
	for len(out) < rows {
		out = append(out, spaces(w))
	}
	return out[:rows]
}

// nowLyricRow 渲染一句歌词：正在唱的那句带底色，已唱过的淡出。
func (a *App) nowLyricRow(text string, idx, active, w int) string {
	text = truncate(text, maxInt(w-8, 8))
	var line string
	switch {
	case idx == active:
		line = styleLyricBand.Render(" " + text + " ")
	case active >= 0 && idx < active:
		line = styleFaint.Render(text)
	default:
		line = styleLyric.Render(text)
	}
	pad := maxInt((w-styledWidth(line))/2, 0)
	return padStyled(spaces(pad)+line, w)
}

// nowLyrics 返回歌词文本与当前行下标；无时间轴时下标为 -1。
func (a *App) nowLyrics(pos time.Duration) ([]string, int) {
	if len(a.now.timeline) > 0 {
		texts := make([]string, len(a.now.timeline))
		for i, cue := range a.now.timeline {
			texts[i] = cue.text
		}
		return texts, lyricIndex(a.now.timeline, pos)
	}
	return lyricLines(a.now.raw), -1
}

// lyricIndex 返回 pos 时刻正在唱的那句下标，还没到第一句时返回 -1。
func lyricIndex(cues []lyricCue, pos time.Duration) int {
	active := -1
	for i, cue := range cues {
		if cue.at <= pos {
			active = i
		} else {
			break
		}
	}
	return active
}

// queueNext 返回队列里的下一首（循环）；队列被切到新歌单/榜单而当前歌还没播完时，
// 下一首就是新列表当前指向的那首。队列不足两首时返回 false。
func (a *App) queueNext() (catalog.Song, bool) {
	if st := a.frameStatus(); st.Song != nil {
		return a.queueNextFor(*st.Song)
	}
	songs := a.queue.Songs()
	if len(songs) <= 1 {
		return catalog.Song{}, false
	}
	return songs[(a.queue.Index()+1)%len(songs)], true
}

// queueNextFor 返回给定当前歌曲之后的下一首（循环），规则与 queueNext 一致，
// 但以调用方传入的当前歌曲为准，避免用到过期的状态快照。
func (a *App) queueNextFor(cur catalog.Song) (catalog.Song, bool) {
	if next, ok := a.queueDetached(cur); ok {
		return next, true
	}
	songs := a.queue.Songs()
	if len(songs) <= 1 {
		return catalog.Song{}, false
	}
	return songs[(a.queue.Index()+1)%len(songs)], true
}

// ---- LRC 时间轴 ----

// lyricTimeline 解析 LRC 时间戳，返回按时间升序的歌词，无时间戳时返回 nil。
// 逐字歌词只取句首时间，否则同一句会被展开多次。
func lyricTimeline(raw string) []lyricCue {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var cues []lyricCue
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		times, rest := splitLRC(line)
		if len(times) == 0 {
			continue
		}
		text := cleanLyricText(rest)
		if text == "" || lrcTag.MatchString(text) || lrcCredit.MatchString(text) {
			continue
		}
		// 句首相连的多个时间戳表示整句重复，行内剩下的时间戳是逐字时间。
		for _, at := range times {
			cues = append(cues, lyricCue{at: at, text: text})
		}
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].at < cues[j].at })
	return cues
}

// splitLRC 取出行首连续的时间戳并返回正文。
// [00:10.00][01:20.00]副歌 得到两个时间戳；[00:00.00]许[00:00.03]嵩 只取第一个。
func splitLRC(line string) ([]time.Duration, string) {
	var times []time.Duration
	for {
		m := lrcHead.FindStringSubmatch(line)
		if m == nil {
			break
		}
		times = append(times, cueTime(m))
		line = line[len(m[0]):]
	}
	return times, line
}

// cleanLyricText 清掉逐字时间戳，并把多余空白压成单个空格。
func cleanLyricText(s string) string {
	return strings.Join(strings.Fields(lrcCue.ReplaceAllString(s, "")), " ")
}

// cueTime 把 [mm:ss.xxx] 的分组转换成时长。
func cueTime(m []string) time.Duration {
	min, _ := strconv.Atoi(m[1])
	sec, _ := strconv.Atoi(m[2])
	ms := 0
	if m[3] != "" {
		frac := m[3]
		for len(frac) < 3 {
			frac += "0"
		}
		ms, _ = strconv.Atoi(frac[:3])
	}
	return time.Duration(min)*time.Minute + time.Duration(sec)*time.Second + time.Duration(ms)*time.Millisecond
}
