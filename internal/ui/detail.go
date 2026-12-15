package ui

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// detailPane 是「歌曲详情」二级页的状态。
type detailPane struct {
	open     bool
	song     catalog.Song
	loading  bool
	lyrics   string
	errMsg   string
	scroll   int
	timeline []lyricCue // 解析好的 LRC 时间轴
	parsed   bool       // timeline 是否已解析
	follow   bool       // 是否让歌词跟着播放进度滚动
}

// detailSizes 根据可用空间挑选封面与歌词区的行数分配。
func detailSizes(w, h int) (coverW, coverH, lyricRows int) {
	// 字符格约 1:2，封面宽取 2×高-2 左右，内部像素才接近正方形。
	switch {
	case w < 40:
		coverW, coverH = 9, 5
	case w < 64:
		coverW, coverH = 13, 6
	case w >= 110 && h >= 46:
		coverW, coverH = 38, 18
	case w >= 88 && h >= 34:
		coverW, coverH = 28, 14
	default:
		coverW, coverH = 22, 10
	}
	// 高度紧张时先压缩封面，至少保留 2 行歌词；再不够就隐藏歌词区。
	// 封面带下方固定留一行播放状态/进度：这些内容每帧都在变，不能压在封面
	// 覆盖行里，否则单元格绑定终端每帧重写整行、擦掉封面后重发，画面会闪烁。
	for coverH > 3 && h-(1+coverH+3) < 2 {
		coverH--
	}
	lyricRows = h - (1 + coverH + 3)
	if lyricRows < 1 {
		lyricRows = 0
	}
	return coverW, coverH, lyricRows
}

// detailLayout 返回详情页的封面尺寸与歌词行数。
func (a *App) detailLayout(w, h int) (int, int, int) {
	return detailSizes(w, h)
}

// detailTimeline 按需解析歌词时间轴，避免每个 tick 重复解析。
func (a *App) detailTimeline() []lyricCue {
	if !a.detail.parsed {
		a.detail.timeline = lyricTimeline(a.detail.lyrics)
		a.detail.parsed = true
	}
	return a.detail.timeline
}

// detailLyrics 返回详情页歌词与当前行；有时间轴时只保留带时间戳的正文行。
func (a *App) detailLyrics() ([]string, int) {
	if timeline := a.detailTimeline(); len(timeline) > 0 {
		texts := make([]string, len(timeline))
		for i, cue := range timeline {
			texts[i] = cue.text
		}
		return texts, a.activeLyricIndex(timeline)
	}
	return lyricLines(a.detail.lyrics), -1
}

// detailArt 返回详情页左侧的视觉框：有真实专辑封面时按终端协议画高清封面
// （Kitty 协议或象限块，外圈带从封面取色的渐变边框），否则退回粒子圆盘 / 字符图样。
func (a *App) detailArt(song catalog.Song, w, h int) []string {
	if a.hasCover(song.Key()) {
		if art := a.artBlock(song.Key(), song.SourceID, w, h); len(art) == h {
			return art
		}
	}
	st := a.status
	playing := st.Song != nil && st.Song.Key() == song.Key() && st.State == media.StatePlaying
	if box := visualBox(a.anim, w, h, playing, nowHueSeed(song)); len(box) == h {
		return box
	}
	return cover(song.SourceID, w, h)
}

// detailInfoMaxW 是右侧信息块的宽度上限，避免宽屏下行太长。
const detailInfoMaxW = 52

// activeLyricIndex 返回当前正在唱的歌词下标；详情页不是当前播放曲时返回 -1。
func (a *App) activeLyricIndex(timeline []lyricCue) int {
	st := a.status
	if st.Song == nil || st.Song.Key() != a.detail.song.Key() {
		return -1
	}
	return lyricIndex(timeline, st.Position)
}

// syncDetailFollow 让详情页歌词跟着播放进度滚动；手动滚动后停住，g 恢复跟随。
func (a *App) syncDetailFollow(st media.Status) {
	if !a.detail.open || !a.detail.follow || st.Song == nil || st.Song.Key() != a.detail.song.Key() {
		return
	}
	_, _, rows := a.detailLayout(a.width-2, a.bodyHeight()-2)
	timeline := a.detailTimeline()
	if rows <= 0 || len(timeline) == 0 {
		return
	}
	active := lyricIndex(timeline, st.Position)
	if active < 0 {
		return
	}
	// 当前行停在歌词区中间，上下都能看到已唱与未唱。
	a.detail.scroll = clampInt(active-(rows-1)/2, 0, maxInt(len(timeline)-rows, 0))
}

// viewDetail 渲染二级页：左侧高清封面 / 粒子视觉盘 + 右侧完整信息 + 下方跟随歌词。
func (a *App) viewDetail(w, h int) string {
	song := a.detail.song
	coverW, coverH, lyricRows := a.detailLayout(w, h)

	right := ""
	if quality := song.QualityLabel(); quality != "" {
		right = styleMuted.Render(quality) + styleFaint.Render(" · ") + styleFaint.Render(song.DurationLabel()+" ")
	} else {
		right = styleFaint.Render(song.DurationLabel() + " ")
	}
	lines := make([]string, 0, h)
	lines = append(lines, a.viewPageHeader("歌曲详情", "i / esc 返回列表", right, w))

	art := a.detailArt(song, coverW, coverH)
	infoW := minInt(maxInt(w-coverW-4, 12), detailInfoMaxW)
	info := a.detailInfo(song, infoW, coverH)
	// 封面与信息块整体居中。
	lead := spaces(maxInt((w-coverW-3-infoW)/2, 1))
	for _, row := range joinCover(info, art, 3) {
		lines = append(lines, padStyled(lead+row, w))
	}
	// 播放状态与进度单独占一行放在封面带下方：它们每帧都在变，
	// 不能与封面共用行，否则会不停触发整张封面重发而闪烁。
	lines = append(lines, padStyled(lead+a.detailTransport(song, coverW+3+infoW), w))

	lines = append(lines, auroraRule(w))

	lyrics, active := a.detailLyrics()
	if lyricRows <= 0 {
		return strings.Join(lines, "\n")
	}

	hint, hintStyle := detailHint(a.detail, lyrics, active)
	head := styleSectionTitle.Render(" 歌词")
	head += hintStyle.Render("  " + truncate(hint, maxInt(w-styledWidth(head)-3, 8)))
	lines = append(lines, padStyled(head, w))

	a.detail.scroll = clampInt(a.detail.scroll, 0, maxInt(len(lyrics)-lyricRows, 0))
	// 行数宽裕时在标题下留一行空白。
	pad := 0
	if lyricRows >= 8 {
		lines = append(lines, "")
		pad = 1
	}
	for i := 0; i < lyricRows-pad; i++ {
		idx := a.detail.scroll + i
		if idx >= len(lyrics) {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, a.detailLyricRow(lyrics[idx], idx, active, w))
	}

	return strings.Join(lines, "\n")
}

// detailHint 返回歌词区标题右侧的状态文案与配色。
func detailHint(pane detailPane, lyrics []string, active int) (string, lipgloss.Style) {
	switch {
	case pane.loading:
		return "加载中 ...", styleMuted
	case pane.errMsg != "":
		return pane.errMsg, styleError
	case len(lyrics) == 0:
		return "该来源没有提供歌词", styleMuted
	case active >= 0 && pane.follow:
		return strconv.Itoa(len(lyrics)) + " 行 · 跟随中 · j/k 手动滚动", styleMuted
	case active >= 0:
		return "手动滚动 · g 恢复跟随", styleMuted
	default:
		return strconv.Itoa(len(lyrics)) + " 行 · j/k 滚动 · g/G 首尾", styleMuted
	}
}

// detailLyricRow 渲染一行歌词：当前行带底色高亮，已唱过的行淡出。
func (a *App) detailLyricRow(text string, idx, active, w int) string {
	text = truncate(text, maxInt(w-8, 8))
	switch {
	case idx == active:
		return padStyled("  "+styleLyricBand.Render(" "+text+" "), w)
	case active >= 0 && idx < active:
		return padStyled(styleFaint.Render("  "+text), w)
	default:
		return padStyled(styleLyric.Render("  "+text), w)
	}
}

// detailKV 渲染一行「标签 + 值」，标签淡显、值用正文色。
func detailKV(label, value string, width int) string {
	labelText := label + "  "
	valW := maxInt(width-textWidth(labelText), 4)
	return styleFaint.Render(labelText) + styleText.Render(truncate(value, valW))
}

// detailInfo 生成详情页右侧的信息块，行数与封面高度对齐。
// 这里只放静态信息：状态与进度条每帧都在变，统一由 detailTransport 画在封面带下方。
func (a *App) detailInfo(song catalog.Song, width, rows int) []string {
	album := strings.TrimSpace(song.Album)
	if album == "" {
		album = "未知专辑"
	}
	quality := song.QualityLabel()
	if quality == "" {
		quality = "未知音质"
	}
	format := strings.ToUpper(strings.TrimSpace(song.Ext))
	if format == "" {
		format = "未知格式"
	}

	lines := []string{
		styleAccent.Render(truncate(song.Title(), width)),
		detailKV("歌手", song.Singer(), width),
		detailKV("专辑", album, width),
		detailKV("来源", song.Badge()+" · "+song.DurationLabel()+" · "+quality+" · "+format, width),
	}

	mark := "未收藏"
	if a.favorites[song.Key()] {
		mark = stylePink.Render("已收藏")
	}
	if song.Rank > 0 {
		lines = append(lines, styleFaint.Render(truncate("排名  第 "+strconv.Itoa(song.Rank)+" 名 · "+mark, width)))
	} else {
		lines = append(lines, styleFaint.Render(truncate("收藏  "+mark, width)))
	}

	// 音量与队列填满信息卡。
	st := a.status
	meta := "音量  " + strconv.Itoa(int(st.Volume*100+0.5)) + "%"
	if a.queue.Len() > 0 {
		meta += " · 队列 " + strconv.Itoa(a.queue.Len()) + " 首（第 " + strconv.Itoa(a.queue.Index()+1) + "）"
	}
	lines = append(lines, styleFaint.Render(truncate(meta, width)))
	if next, ok := a.queueNext(); ok {
		lines = append(lines, styleFaint.Render(truncate("下一首  "+next.Title()+" · "+next.Singer(), width)))
	}

	for len(lines) < rows {
		lines = append(lines, "")
	}
	if len(lines) > rows {
		// 行数不够时优先保留最后的队列信息，砍中间次要信息。
		tail := lines[len(lines)-1]
		lines = append(lines[:rows-1], tail)
	}
	return lines
}

// detailTransport 渲染封面带下方的播放状态与进度行。
// 播放中这里每帧都在变（跳动指示与进度条），必须落在封面覆盖行之外：
// WezTerm 等把图像绑在单元格上的终端在整行重写时会擦掉图像，压在封面行里
// 就会每帧重发整张封面，画面持续闪烁。
func (a *App) detailTransport(song catalog.Song, width int) string {
	width = maxInt(width, 8)
	st := a.status
	if st.Song == nil || st.Song.Key() != song.Key() {
		return styleFaint.Render(truncate("enter 播放 · space 暂停 · f 收藏 · a 加队列 · esc 返回", width))
	}
	state := st.State.String()
	if st.Message != "" {
		state = st.Message
	}
	prefix := ""
	if st.State == media.StatePlaying {
		prefix = beatFrame(a.anim) + " "
	}
	label := truncate("状态  "+state, maxInt(width-textWidth(prefix), 6))
	var badge string
	switch st.State {
	case media.StatePlaying:
		badge = stylePlaying.Render(prefix + label)
	case media.StateError:
		badge = styleError.Render(label)
	default:
		badge = styleAccent.Render(label)
	}
	rem := width - styledWidth(badge) - 2
	if st.Duration > 0 && rem >= 14 {
		return badge + "  " + a.nowProgress(rem, st)
	}
	return padStyled(badge, width)
}

var lrcTag = regexp.MustCompile(`^\[[^\]]*\]$`)

// lyricLines 把 LRC 歌词清洗成纯文本行，去掉时间戳与制作信息。
func lyricLines(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := make([]string, 0, 64)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 逐字歌词的时间戳散在句中，统一由 cleanLyricText 清掉。
		cleaned := cleanLyricText(line)
		if cleaned == "" || lrcTag.MatchString(cleaned) || lrcCredit.MatchString(cleaned) {
			continue
		}
		out = append(out, cleaned)
	}
	return out
}
