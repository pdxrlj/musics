package ui

import (
	"context"
	"image"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
	"music_demo/internal/store"
)

// Tab 是顶部的五个功能页。
type Tab int

const (
	TabDiscover Tab = iota
	TabSearch
	TabRank
	TabHistory
	TabFavorites
	TabSettings
)

var tabTitles = []string{"推荐", "搜索", "排行", "历史", "收藏", "设置"}

// App 是 bubbletea 的根 Model。
// playerControl 是界面用到的播放器能力；抽成接口方便测试替换。
type playerControl interface {
	Play(ctx context.Context, song catalog.Song)
	Prefetch(ctx context.Context, song catalog.Song)
	Toggle()
	Seek(delta time.Duration)
	SeekTo(target time.Duration)
	SetVolume(v float64)
	Volume() float64
	Status() media.Status
	AudioError() string
}

type App struct {
	cat    *catalog.Catalog
	store  *store.Store
	player playerControl
	queue  *catalog.Queue

	sources         []*catalog.Source
	rankSources     []*catalog.Source
	discoverSources []*catalog.Source

	width     int
	height    int
	tab       Tab
	showHelp  bool
	showError bool

	search   searchPane
	rank     rankPane
	discover discoverPane
	history  libraryPane
	favs     libraryPane
	detail   detailPane
	picker   sourcePicker
	now      nowPane

	favorites      map[string]bool
	lyricsCache    map[string]string
	coverImages    map[string]image.Image // 已解码的专辑封面
	coverLines     map[string][]string    // 渲染好的封面字符画，键含尺寸
	coverTried     map[string]bool        // 正在请求中的封面键，避免重复请求
	coverFailAt    map[string]time.Time   // 封面下载失败的时间，过一阵子再重试
	coverURLs      map[string]string      // 封面键到地址的映射，屏幕上的封面缺图时按它补拉
	coverUse       map[string]int64       // 封面最近一次被使用（显示或写入）的顺序，用于淘汰
	coverClock     int64
	visibleCovers  []coverWant // 本帧屏幕上正在显示的封面槽位，tick 时补拉缺图
	coverDir       string      // 封面磁盘缓存目录
	coverOff       bool        // 关掉真实封面，只用按来源生成的字符封面
	needRankHint   bool
	mouse          mouseState
	anim           int
	nowBar         barHit // 播放页进度条的屏幕位置，每帧重新登记
	bottomBar      barHit // 底部播放条进度行的屏幕位置
	discoverGeom   discoverGeom
	rankGeom       rankGeom // 排行页来源胶囊与榜单目录的鼠标命中区
	artReqs        []artRequest
	frameImages    []tea.Image       // 本帧要叠加的高清封面，由 View() 交给 Bubble Tea v2 绘制
	imgProto       imageProtocol     // 终端封面图渲染协议
	overlaySeq     string            // WezTerm/ConPTY 专用：每帧写完后追加的 iTerm2 发图序列
	overlayMu      sync.Mutex        // 保护 overlaySeq（渲染 goroutine 与输出 writer 共享）
	itermB64       map[string]string // iTerm2 发图 base64 缓存，按 key+尺寸
	plFilterInput  textinput.Model   // 推荐页歌单栏的过滤输入框
	plFilterFocus  bool              // 歌单过滤输入框是否聚焦
	playlistFavs   []model.Playlist  // 收藏并置顶的歌单（最近收藏在前）
	playlistFavSet map[string]bool   // 收藏歌单键集合（store.PlaylistKey）
	accounts       accountPane       // 扫码登录浮层（u 打开）
	accountCookies map[string]string // 各平台登录 Cookie（键为来源 ID，值持久化在 settings）
	accountHit     tabSpan           // 侧栏 / 顶栏「账号」按钮的点击区
	accountHitOK   bool              // 本帧是否画出了账号按钮
	drag           *dragState        // 正在拖动进度条时的会话状态
	tabStack       []Tab             // 标签页来路，供 esc 回退
	navFocus       bool              // 键盘焦点在左侧导航栏：j/k 切换页面，右/enter/esc 回到内容区
	coverSongKey   string            // 最近一次为「正在播放」请求过封面的歌曲键，切歌时更新
	timeNow        func() time.Time  // 可注入的时钟，测试用；为 nil 时用 time.Now
	repeatKey      string            // 上一次被处理的列表移动键
	repeatLast     time.Time         // 上一次同键按键事件的时间（含被丢弃的连发）
	wheelKey       string            // 上一次被处理的滚轮方向
	wheelLast      time.Time         // 上一次同方向滚轮事件的时间
	wheelAccept    time.Time         // 上一次被接受的滚轮事件的时间
	escAt          time.Time         // 上一次在根层按 esc 的时间，用于二次确认退出

	noticeText string
	noticeAt   time.Time
	lastErr    string
	lastSwap   string
	finishedKy string

	streaming       bool // true=流式播放（边下边播），false=完整下载缓存后播放
	settingsCursor  int  // 设置页当前选中的配置项
	settingsConfirm bool // 设置页清空缓存等待二次确认
	cacheStats      media.CacheStats
	coverStats      dirStats

	// status 是渲染前抓取的播放状态快照，一帧内只取一次。
	status media.Status
}

// New 组装 UI 状态。
func New(cat *catalog.Catalog, st *store.Store, player *media.Player) *App {
	input := textinput.New()
	input.Prompt = "› "
	input.Placeholder = "输入歌名 / 歌手，回车搜索"
	input.CharLimit = 64

	sources := cat.Sources()
	var rankSources []*catalog.Source
	var discoverSources []*catalog.Source
	for _, src := range sources {
		if src.HasRanking() {
			rankSources = append(rankSources, src)
		}
		if src.HasDiscover() {
			discoverSources = append(discoverSources, src)
		}
	}
	// 汽水音乐（抖音生态）排第一，默认打开它的推荐页。
	for i, src := range discoverSources {
		if src.ID == "soda" && i > 0 {
			discoverSources = append([]*catalog.Source{src}, append(discoverSources[:i], discoverSources[i+1:]...)...)
			break
		}
	}

	// 首次使用需要引导用户去排行榜。
	needRankHint := true
	if st != nil {
		needRankHint = st.Setting("hint_rank") != "1"
	}
	streaming := true
	if st != nil && st.Setting("streaming") == "0" {
		streaming = false
	}
	if player != nil {
		player.SetStreaming(streaming)
	}

	app := &App{
		cat:             cat,
		store:           st,
		player:          player,
		queue:           &catalog.Queue{},
		sources:         sources,
		rankSources:     rankSources,
		discoverSources: discoverSources,
		search:          searchPane{input: input, sourceIdx: -1},
		discover:        discoverPane{srcIdx: 0},
		history:         libraryPane{kind: kindHistory},
		favs:            libraryPane{kind: kindFavorites},
		favorites:       map[string]bool{},
		lyricsCache:     map[string]string{},
		coverImages:     map[string]image.Image{},
		coverLines:      map[string][]string{},
		coverTried:      map[string]bool{},
		coverFailAt:     map[string]time.Time{},
		coverURLs:       map[string]string{},
		coverUse:        map[string]int64{},
		coverDir:        coverCacheDir(st),
		needRankHint:    needRankHint,
		streaming:       streaming,
		imgProto:        detectImageProtocol(),
	}
	app.initPlaylistFilter()
	app.refreshInputTheme()
	app.initAccounts()
	if st != nil {
		if favs, err := st.PlaylistFavorites(); err == nil {
			app.playlistFavs = favs
			app.playlistFavSet = make(map[string]bool, len(favs))
			for _, pl := range favs {
				app.playlistFavSet[store.PlaylistKey(pl)] = true
			}
		}
	}
	return app
}

// refreshInputTheme 把当前主题配色同步到搜索输入框。
func (a *App) refreshInputTheme() {
	text := lipgloss.NewStyle().Foreground(colorText)
	placeholder := lipgloss.NewStyle().Foreground(colorFaint)
	prompt := lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styles := textinput.Styles{
		Focused: textinput.StyleState{
			Text:        text,
			Placeholder: placeholder,
			Suggestion:  placeholder,
			Prompt:      prompt,
		},
		Blurred: textinput.StyleState{
			Text:        text,
			Placeholder: placeholder,
			Suggestion:  placeholder,
			Prompt:      prompt,
		},
		Cursor: textinput.CursorStyle{
			Color: colorAccent2,
			Shape: tea.CursorBlock,
			Blink: true,
		},
	}
	a.search.input.SetStyles(styles)
	a.plFilterInput.SetStyles(styles)
}

// Init 载入本地数据并启动定时刷新。
func (a *App) Init() tea.Cmd {
	if msg := a.player.AudioError(); msg != "" {
		a.setNotice("音频设备不可用: " + msg)
	}
	return tea.Batch(
		textinput.Blink,
		tea.RequestBackgroundColor,
		tickCmd(),
		a.ensureTabLoaded(),
		a.loadFavoritesCmd(),
		a.loadLibraryCmd(kindHistory),
		a.loadLibraryCmd(kindFavorites),
		a.loadSearchHistoryCmd(),
		a.loadSearchHotWordsCmd(),
		a.loadSettingsStatsCmd(),
	)
}

func tickCmd() tea.Cmd {
	return tickCmdAfter(250 * time.Millisecond)
}

// tickCmdAfter 用指定间隔安排下一次刷新。
func tickCmdAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{} })
}

// Update 处理窗口事件、按键与各类异步结果。
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height

		a.search.input.SetWidth(clampInt(msg.Width-28, 20, 64))
		// 尺寸变化后旧画面的行会错位，不清屏会留下上一帧的残留。
		return a, tea.ClearScreen
	case tea.BackgroundColorMsg:
		applyTheme(msg.IsDark())
		a.refreshInputTheme()
		return a, nil
	case tea.KeyPressMsg:
		return a.handleKey(msg)
	case tea.PasteMsg:
		if a.tab == TabSearch && a.search.focus {
			var cmd tea.Cmd
			a.search.input, cmd = a.search.input.Update(msg)
			return a, cmd
		}
		if a.tab == TabDiscover && a.plFilterFocus {
			old := a.plFilterInput.Value()
			var cmd tea.Cmd
			a.plFilterInput, cmd = a.plFilterInput.Update(msg)
			if a.plFilterInput.Value() != old {
				a.applyPlaylistFilter()
			}
			return a, cmd
		}
		return a, nil
	case tea.MouseMsg:
		return a.handleMouse(msg)
	case tickMsg:
		return a.handleTick()
	case lyricsMsg:
		return a.onLyrics(msg)
	case searchDoneMsg:
		return a.onSearchDone(msg)
	case searchHistoryMsg:
		return a.onSearchHistory(msg)
	case hotWordsMsg:
		return a.onHotWords(msg)
	case rankListsMsg:
		return a.onRankLists(msg)
	case rankSongsMsg:
		return a.onRankSongs(msg)
	case discoverCatsMsg:
		return a.onDiscoverCats(msg)
	case discoverPlaylistsMsg:
		return a.onDiscoverPlaylists(msg)
	case discoverSongsMsg:
		return a.onDiscoverSongs(msg)
	case libraryMsg:
		return a.onLibrary(msg)
	case favoriteKeysMsg:
		if msg.err == nil && msg.keys != nil {
			a.favorites = msg.keys
		}
		return a, nil
	case favoriteToggledMsg:
		return a.onFavoriteToggled(msg)
	case coverMsg:
		// 请求结束，清掉在途标记；失败时记下时间，稍后由 tick 对仍在屏幕上的封面重试。
		delete(a.coverTried, msg.key)
		if msg.img != nil {
			delete(a.coverFailAt, msg.key)
			a.putCoverImage(msg.key, msg.img)
		} else if a.coverFailAt != nil {
			a.coverFailAt[msg.key] = a.nowTime()
		}
		return a, nil
	case opDoneMsg:
		if msg.err != nil {
			a.setNotice(msg.err.Error())
		} else if msg.text != "" {
			a.setNotice(msg.text)
		}
		return a, nil
	case settingsStatsMsg:
		a.cacheStats = msg.audio
		a.coverStats = msg.covers
		return a, nil
	case loginQRMsg:
		return a, a.onLoginQR(msg)
	case loginResultMsg:
		return a, a.onLoginResult(msg)
	case loginPollMsg:
		return a, a.onLoginPoll(msg)
	case coverCacheClearedMsg:
		a.resetCoverCache()
		a.setNotice("已清空封面缓存")
		return a, a.loadSettingsStatsCmd()
	}

	if a.search.focus {
		var cmd tea.Cmd
		a.search.input, cmd = a.search.input.Update(msg)
		return a, cmd
	}
	return a, nil
}

func (a *App) handleTick() (tea.Model, tea.Cmd) {
	a.anim++
	st := a.player.Status()
	// 切歌后播放页跟着换歌并重新拉歌词。
	lyricCmd := a.syncNowSong(st)
	// 播放页的歌词也跟着进度走。
	a.syncDetailFollow(st)
	// 当前播放歌曲变化（含自动换源）时拉取封面，侧边栏「正在播放」缩略图才能显示真实封面。
	// 另外补拉屏幕上缺图的封面（滚动出来的歌单卡片、被淘汰或上次下载失败的封面）。
	coverCmd := tea.Batch(a.syncPlayingCover(st), a.ensureVisibleCoversCmd())
	// 缓存优先模式下预取队列里的下一首；流式播放时把带宽留给当前歌曲。
	if !a.streaming {
		a.prefetchNext(st)
	}
	// 播放页/详情页开着时提高帧率，粒子才顺得起来；其余页面保持 250ms。
	next := func() tea.Cmd {
		d := 250 * time.Millisecond
		if (a.now.open || a.detail.open) && (st.State == media.StatePlaying || st.State == media.StatePaused) {
			d = 120 * time.Millisecond
		}
		return tea.Batch(tickCmdAfter(d), lyricCmd, coverCmd)
	}

	if st.State == media.StateError && st.Message != "" && st.Message != a.lastErr {
		a.lastErr = st.Message
		a.setNotice("播放失败: " + st.Message)
	}
	// 原版本不可播、播放器自动换版本时提示用户。
	if st.Swap != a.lastSwap {
		a.lastSwap = st.Swap
		if st.Swap != "" {
			a.setNotice(st.Swap)
		}
	}
	if st.State == media.StatePlaying {
		a.lastErr = ""
	}
	if st.State == media.StateFinished && st.Song != nil {
		key := st.Song.Key()
		if a.finishedKy == key {
			return a, next()
		}
		a.finishedKy = key
		if song, ok := a.advanceAfterFinish(*st.Song); ok {
			// 自动接下一首的同时必须续上 tick 链：只返回 startPlay 会让界面停止轮询，
			// 下一首播完就再也不会自动切歌，进度条与歌词也会冻住。
			return a, tea.Batch(a.startPlay(song), next())
		}
		a.setNotice("播放结束")
		return a, next()
	} else {
		a.finishedKy = ""
	}
	return a, next()
}

// 列表移动键按住时的连发处理：
// 终端会把系统按住产生的自动连发（约 30ms 一次）逐个转发成按键事件，
// 如果全部生效，按住 1 秒就会从榜单中间直接滑过十几个榜单。
// 这里把「同键且间隔很短」的事件识别为按住连发并直接丢弃：按住方向键只走一步，
// 不会一路滑到底；人手两次按键的间隔通常大于 100ms，不受影响。
const keyRepeatDropGap = 100 * time.Millisecond

// 鼠标滚轮快速滚动时事件间隔可能只有几十毫秒，按住期间每 keyWheelEvery 生效一次（约 3~4 次/秒）。
const (
	keyWheelBurstGap = 100 * time.Millisecond
	keyWheelEvery    = 260 * time.Millisecond
)

// nowTime 返回当前时间；测试可以通过 a.timeNow 注入时钟。
func (a *App) nowTime() time.Time {
	if a.timeNow != nil {
		return a.timeNow()
	}
	return time.Now()
}

// isListRepeatDropped 判断这次列表移动键是否属于按住产生的自动连发，需要丢弃。
func (a *App) isListRepeatDropped(key string) bool {
	switch key {
	case "up", "down", "j", "k", "pgup", "pgdown":
	default:
		return false
	}
	now := a.nowTime()
	if key != a.repeatKey {
		a.repeatKey = key
		a.repeatLast = now
		return false
	}
	gap := now.Sub(a.repeatLast)
	a.repeatLast = now
	return gap < keyRepeatDropGap
}

// isWheelRepeatThrottled 判断这次滚轮事件是否属于快速连续滚动且还没到下一次生效时间。
func (a *App) isWheelRepeatThrottled(key string) bool {
	now := a.nowTime()
	if key != a.wheelKey {
		a.wheelKey = key
		a.wheelLast = now
		a.wheelAccept = now
		return false
	}
	gap := now.Sub(a.wheelLast)
	a.wheelLast = now
	if gap < keyWheelBurstGap && now.Sub(a.wheelAccept) < keyWheelEvery {
		return true
	}
	a.wheelAccept = now
	return false
}

func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key != "esc" {
		// 连续两次 esc 才确认退出，按其它键会重置。
		a.escAt = time.Time{}
	}

	if key == "ctrl+c" {
		return a, tea.Quit
	}
	if a.tab != TabSettings && !a.plFilterFocus && a.isListRepeatDropped(key) {
		return a, nil
	}
	if a.picker.open {
		return a, a.handlePickerKey(key)
	}
	if a.accounts.open {
		return a, a.handleAccountsKey(key)
	}
	if a.now.open {
		return a, a.handleNowKey(key)
	}
	if a.detail.open {
		return a, a.handleDetailKey(key)
	}
	if a.showError {
		switch key {
		case "esc", "e", "q":
			a.showError = false
		}
		return a, nil
	}
	if a.showHelp {
		switch key {
		case "?", "esc", "q":
			a.showHelp = false
		}
		return a, nil
	}
	if a.tab == TabSettings {
		if handled, cmd := a.handleSettingsKey(key); handled {
			return a, cmd
		}
	}
	if a.tab == TabSearch && a.search.focus {
		return a.handleSearchInput(key, msg)
	}
	if a.tab == TabDiscover && a.plFilterFocus {
		return a.handlePlaylistFilterKey(key, msg)
	}
	if a.navFocus {
		if handled, cmd := a.handleNavFocusKey(key); handled {
			return a, cmd
		}
		// 其它按键先退出侧栏焦点，再按常规逻辑处理。
		a.navFocus = false
	}

	switch key {
	case "q":
		return a, tea.Quit
	case "ctrl+l":
		// 画面被外部输出弄脏时清屏重绘；封面由 Bubble Tea v2 按 View.Images 自动补画。
		a.setNotice("已重绘界面")
		return a, tea.ClearScreen
	case "?":
		a.showHelp = true
	case "i":
		return a, a.openDetailCmd()
	case "v":
		return a, a.openNowPlaying()
	case "u":
		return a, a.openAccounts()
	case "e":
		if a.lastErr == "" {
			a.setNotice("当前没有播放错误记录")
		} else {
			a.showError = true
		}
	case "o":
		return a, a.cycleSortCmd(false)
	case "O":
		return a, a.cycleSortCmd(true)
	case "esc":
		return a, a.handleEscape()
	case "/":
		if a.tab == TabDiscover && a.discover.focus == 1 {
			return a, a.openPlaylistFilter()
		}
		cmd := a.switchTab(TabSearch)
		a.search.focus = true
		a.search.suggestBrowsing = false
		a.escAt = time.Time{}
		return a, tea.Batch(cmd, a.search.input.Focus())
	case "tab":
		return a, a.switchTab(Tab((int(a.tab) + 1) % len(tabTitles)))
	case "shift+tab":
		return a, a.switchTab(Tab((int(a.tab) + len(tabTitles) - 1) % len(tabTitles)))
	case "1", "2", "3", "4", "5", "6":
		return a, a.switchTab(Tab(int(key[0] - '1')))
	case "j", "down":
		return a, a.moveCursor(1)
	case "k", "up":
		return a, a.moveCursor(-1)
	case "g", "home":
		return a, a.jumpTop()
	case "G", "end":
		return a, a.jumpBottom()
	case "pgdown", "ctrl+d":
		return a, a.moveCursor(a.listRows() / 2)
	case "pgup", "ctrl+u":
		return a, a.moveCursor(-a.listRows() / 2)
	case "enter":
		return a, a.enterPressed()
	case " ", "space":
		a.player.Toggle()
	case "n":
		return a, a.playNext()
	case "p":
		return a, a.playPrev()
	case "[":
		a.seekBy(-5 * time.Second)
	case "]":
		a.seekBy(5 * time.Second)
	case "-", "_":
		a.changeVolume(-0.05)
	case "=", "+":
		a.changeVolume(0.05)
	case "f":
		if a.tab == TabDiscover && a.discover.focus == 1 {
			return a, a.togglePlaylistFavoriteCmd()
		}
		return a, a.toggleFavoriteCmd()
	case "a":
		return a, a.appendQueueCmd()
	case "A":
		return a, a.playSelection(true)
	case "d":
		return a, a.deleteCmd()
	case "c":
		return a, a.clearCmd()
	case "r":
		return a, a.reloadCmd()
	case "C":
		if a.tab == TabSettings {
			return a, a.clearCoverCacheCmd()
		}
	case "s":
		a.openSourcePicker()
	case "left":
		if a.sidebarWidth() > 0 {
			switch a.tab {
			case TabDiscover:
				if a.discover.focus == 0 {
					a.navFocus = true
					return a, nil
				}
				return a, a.discoverMoveFocus(-1)
			case TabRank:
				if a.rank.focus == 0 {
					a.navFocus = true
					return a, nil
				}
				a.rank.focus = 0
				return a, nil
			default:
				// 搜索 / 历史 / 收藏页：左方向键把焦点移到左侧导航栏。
				a.navFocus = true
				return a, nil
			}
		}
		if a.tab == TabDiscover {
			return a, a.discoverMoveFocus(-1)
		}
		if a.tab == TabRank {
			a.rank.focus = 0
		} else {
			a.seekBy(-5 * time.Second)
		}
	case "right":
		if a.tab == TabDiscover {
			return a, a.discoverMoveFocus(1)
		}
		if a.tab == TabRank {
			a.enterRankSongs()
		} else {
			a.seekBy(5 * time.Second)
		}
	case "h":
		a.seekBy(-5 * time.Second)
	case "l":
		a.seekBy(5 * time.Second)
	}
	return a, nil
}

// handleNavFocusKey 处理侧栏焦点下的按键：j/k 或上下循环切换页面，
// 右方向键 / enter / esc 回到内容区，数字键直接跳页。
func (a *App) handleNavFocusKey(key string) (bool, tea.Cmd) {
	switch key {
	case "up", "k", "shift+tab":
		return true, a.navStep(-1)
	case "down", "j", "tab":
		return true, a.navStep(1)
	case "left":
		return true, nil
	case "right", "enter", "esc":
		a.navFocus = false
		return true, nil
	case "1", "2", "3", "4", "5", "6":
		return true, a.switchTab(Tab(int(key[0] - '1')))
	}
	return false, nil
}

// navStep 在侧栏焦点下切换到相邻页面，并保持焦点留在侧栏。
func (a *App) navStep(dir int) tea.Cmd {
	n := len(tabTitles)
	a.navFocus = true
	return a.switchTab(Tab((int(a.tab) + dir + n) % n))
}

func (a *App) handleSearchInput(key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		a.search.focus = false
		a.search.suggestBrowsing = false
		a.search.input.Blur()
		a.escAt = time.Time{}
		a.setNotice("已退出输入 · / 重新输入 · j/k 选歌 · esc 再按一次回退")
		return a, nil
	case "enter":
		// 输入框为空且建议列表可见时，回车直接搜索当前高亮的建议词。
		if strings.TrimSpace(a.search.input.Value()) == "" {
			if item, ok := a.selectedSuggestion(); ok {
				return a, a.runSuggestionSearch(item.keyword)
			}
		}
		a.search.focus = false
		a.search.suggestBrowsing = false
		a.search.input.Blur()
		return a, a.runSearchCmd()
	case "up", "down":
		dir := 1
		if key == "up" {
			dir = -1
		}
		if a.suggestionStep(dir) {
			return a, nil
		}
	case "tab":
		a.search.focus = false
		a.search.suggestBrowsing = false
		a.search.input.Blur()
		return a, a.switchTab(TabRank)
	}
	old := a.search.input.Value()
	var cmd tea.Cmd
	a.search.input, cmd = a.search.input.Update(msg)
	if a.search.input.Value() != old {
		a.search.suggestBrowsing = false
		a.search.suggestSel = 0
		a.search.suggestOff = 0
		a.clampSuggestion()
	}
	return a, cmd
}

// ---- 标签页切换与返回 ----

// switchTab 切换标签页，并记下来路供 esc 回退。
func (a *App) switchTab(t Tab) tea.Cmd {
	a.settingsConfirm = false
	if a.plFilterFocus && t != TabDiscover {
		a.plFilterFocus = false
		a.plFilterInput.Blur()
	}
	if t == a.tab {
		return a.ensureTabLoaded()
	}
	if len(a.tabStack) >= 8 {
		a.tabStack = a.tabStack[1:]
	}
	a.tabStack = append(a.tabStack, a.tab)
	a.tab = t
	a.escAt = time.Time{}
	return a.ensureTabLoaded()
}

// goBackTab 回退到上一个标签页；没有可回退的来路时返回 false。
func (a *App) goBackTab() (tea.Cmd, bool) {
	for len(a.tabStack) > 0 {
		last := a.tabStack[len(a.tabStack)-1]
		a.tabStack = a.tabStack[:len(a.tabStack)-1]
		if last == a.tab {
			continue
		}
		a.tab = last
		a.settingsConfirm = false
		a.escAt = time.Time{}
		return a.ensureTabLoaded(), true
	}
	return nil, false
}

// handleEscape 逐级返回上一个标签页；已在最外层时连按两次退出。
func (a *App) handleEscape() tea.Cmd {
	if cmd, ok := a.goBackTab(); ok {
		a.setNotice("已返回「" + tabTitles[int(a.tab)] + "」 · esc 再退一步，q 退出")
		return cmd
	}
	if !a.escAt.IsZero() && time.Since(a.escAt) < 2*time.Second {
		a.escAt = time.Time{}
		return tea.Quit
	}
	a.escAt = time.Now()
	a.setNotice("再按一次 esc 退出播放器（或直接按 q / ctrl+c）")
	return nil
}

// ---- 光标与选择 ----

func (a *App) activeList() *songList {
	if a.searchShowingSuggestions() {
		return nil
	}
	switch a.tab {
	case TabDiscover:
		if a.discover.focus == 2 {
			return &a.discover.songs
		}
		return nil
	case TabSearch:
		return &a.search.list
	case TabHistory:
		return &a.history.list
	case TabFavorites:
		return &a.favs.list
	case TabRank:
		if a.rank.focus == 0 {
			return nil
		}
		return &a.rank.songs
	}
	return nil
}

func (a *App) moveCursor(delta int) tea.Cmd {
	if a.tab == TabSettings {
		a.moveSettingsCursor(delta)
		return nil
	}
	if a.searchShowingSuggestions() {
		a.moveSuggestion(delta)
		return nil
	}
	if a.tab == TabDiscover {
		return a.discoverMove(delta)
	}
	if a.tab == TabRank && a.rank.focus == 0 {
		if len(a.rank.lists) == 0 {
			return nil
		}
		a.rank.listSel = clampInt(a.rank.listSel+delta, 0, len(a.rank.lists)-1)
		a.rankScrollWindow()
		return a.loadRankSongsCmd(a.rank.lists[a.rank.listSel])
	}
	if list := a.activeList(); list != nil {
		list.Move(delta, a.listRows())
	}
	return nil
}

func (a *App) jumpTop() tea.Cmd {
	if a.searchShowingSuggestions() {
		a.search.suggestSel = 0
		a.ensureSuggestionVisible()
		return nil
	}
	if a.tab == TabDiscover {
		a.discoverJump(-1 << 20)
		return nil
	}
	if a.tab == TabRank && a.rank.focus == 0 {
		a.rank.listSel = 0
		if len(a.rank.lists) > 0 {
			a.rankScrollWindow()
			return a.loadRankSongsCmd(a.rank.lists[0])
		}
		return nil
	}
	if list := a.activeList(); list != nil {
		list.MoveTop()
	}
	return nil
}

func (a *App) jumpBottom() tea.Cmd {
	if a.searchShowingSuggestions() {
		a.search.suggestSel = maxInt(len(a.suggestions())-1, 0)
		a.ensureSuggestionVisible()
		return nil
	}
	if a.tab == TabDiscover {
		a.discoverJump(1 << 20)
		return nil
	}
	if a.tab == TabRank && a.rank.focus == 0 {
		if len(a.rank.lists) > 0 {
			a.rank.listSel = len(a.rank.lists) - 1
			a.rankScrollWindow()
			return a.loadRankSongsCmd(a.rank.lists[a.rank.listSel])
		}
		return nil
	}
	if list := a.activeList(); list != nil {
		list.MoveBottom(a.listRows())
	}
	return nil
}

// discoverJump 把当前聚焦栏的光标一次移到首/尾。
func (a *App) discoverJump(delta int) {
	d := &a.discover
	switch d.focus {
	case 0:
		if len(d.cats) > 0 {
			target := 0
			if delta > 0 {
				target = len(d.cats) - 1
			}
			_ = a.discoverMove(target - d.catSel)
		}
	case 1:
		if len(d.playlists) > 0 {
			target := 0
			if delta > 0 {
				target = len(d.playlists) - 1
			}
			_ = a.discoverMove(target - d.plSel)
		}
	default:
		if d.songs.Len() > 0 {
			if delta > 0 {
				d.songs.MoveBottom(a.discoverSongRows())
			} else {
				d.songs.MoveTop()
			}
		}
	}
}

func (a *App) enterPressed() tea.Cmd {
	if a.tab == TabSettings {
		return a.activateSettingsItem()
	}
	if a.searchShowingSuggestions() {
		if item, ok := a.selectedSuggestion(); ok {
			return a.runSuggestionSearch(item.keyword)
		}
		return nil
	}
	if a.tab == TabDiscover {
		return a.discoverEnter()
	}
	if a.tab == TabRank && a.rank.focus == 0 {
		a.enterRankSongs()
		if a.rank.songs.Len() == 0 && len(a.rank.lists) > 0 {
			return a.loadRankSongsCmd(a.rank.lists[a.rank.listSel])
		}
		return nil
	}
	return a.playSelection(false)
}

// enterRankSongs 把焦点移进排行页右栏的歌曲列表，并把该榜单设为播放队列，
// 当前歌播完后接着播榜单里的下一首。
func (a *App) enterRankSongs() {
	a.rank.focus = 1
	a.adoptQueue(&a.rank.songs)
}

func (a *App) playSelection(fromStart bool) tea.Cmd {
	list := a.activeList()
	if list == nil || len(list.songs) == 0 {
		a.setNotice("列表为空，先搜索或刷新榜单")
		return nil
	}
	start := list.cursor
	if fromStart {
		start = 0
	}
	a.queue.Set(list.songs, start)
	song, ok := a.queue.Current()
	if !ok {
		return nil
	}
	return a.startPlay(song)
}

func (a *App) playNext() tea.Cmd {
	if a.queue.Len() == 0 {
		return a.playSelection(false)
	}
	// 正在播的歌不在队列当前位置（播放途中进了新歌单/榜单）：先播队列当前指向的那首。
	if st := a.frameStatus(); st.Song != nil {
		if cur, ok := a.queueDetached(*st.Song); ok {
			return a.startPlay(cur)
		}
	}
	song, ok := a.queue.Next()
	if !ok {
		return nil
	}
	return a.startPlay(song)
}

func (a *App) playPrev() tea.Cmd {
	if a.queue.Len() == 0 {
		return a.playSelection(false)
	}
	song, ok := a.queue.Prev()
	if !ok {
		return nil
	}
	return a.startPlay(song)
}

func (a *App) startPlay(song catalog.Song) tea.Cmd {
	a.queueFocus(song)
	a.finishedKy = ""
	a.lastErr = ""
	a.coverSongKey = song.Key()
	a.player.Play(context.Background(), song)
	historyCmd := func() tea.Msg {
		if err := a.store.AddHistory(song); err != nil {
			return opDoneMsg{err: err}
		}
		return nil
	}
	// 立刻拉取正在播放歌曲的封面，供侧边栏缩略图使用。
	return tea.Batch(a.loadCoverCmd(song), historyCmd)
}

// queueFocus 让队列当前指向正在播放的歌，保证播完能按队列续播：
// 已在队列里就跳过去；不在队列里（比如从详情页直接播放）就按当前列表重建队列，
// 列表里也没有时单曲成队。
func (a *App) queueFocus(song catalog.Song) {
	if cur, ok := a.queue.Current(); ok && cur.Key() == song.Key() {
		return
	}
	if i := a.queue.IndexOf(song.Key()); i >= 0 {
		_, _ = a.queue.Jump(i)
		return
	}
	if list := a.activeList(); list != nil {
		if i := songIndex(list.songs, song.Key()); i >= 0 {
			a.queue.Set(list.songs, i)
			return
		}
	}
	a.queue.Set([]catalog.Song{song}, 0)
}

// adoptQueue 把用户刚进入的歌单/榜单设为播放队列，当前歌播完后接着播这个列表：
// 正在播放的歌若在列表里，下标停在它上面；不在列表里时下标停在列表高亮处，
// 播完先从这一首开始播这个列表（见 queueDetached）。
func (a *App) adoptQueue(list *songList) {
	if list == nil || len(list.songs) == 0 {
		return
	}
	start := clampInt(list.cursor, 0, len(list.songs)-1)
	if st := a.frameStatus(); st.Song != nil {
		if i := songIndex(list.songs, st.Song.Key()); i >= 0 {
			start = i
		}
	}
	a.queue.Set(list.songs, start)
}

// queueDetached 判断正在播放的歌是否与队列当前指向的歌不同：
// 播放途中进入另一个歌单/榜单时队列已切到该列表，而正在播的还是之前那首。
// 命中时返回队列当前指向的那首，即播完后应该接着播的歌。
func (a *App) queueDetached(cur catalog.Song) (catalog.Song, bool) {
	if now, ok := a.queue.Current(); ok && now.Key() != cur.Key() {
		return now, true
	}
	return catalog.Song{}, false
}

// advanceAfterFinish 决定当前歌播完后接哪一首：队列被切到新歌单/榜单时先播列表
// 当前指向的那首，否则按队列顺序放下一首；队列只剩正在播的这一首时结束播放。
func (a *App) advanceAfterFinish(cur catalog.Song) (catalog.Song, bool) {
	if now, ok := a.queueDetached(cur); ok {
		return now, true
	}
	if a.queue.Len() <= 1 {
		return catalog.Song{}, false
	}
	return a.queue.Next()
}

// songIndex 返回歌曲键在列表里的下标，找不到返回 -1。
func songIndex(songs []catalog.Song, key string) int {
	for i, s := range songs {
		if s.Key() == key {
			return i
		}
	}
	return -1
}

// prefetchNext 把队列里即将播放的下一首预取进播放器的环形缓存。
// 命中缓存、正在播放或已有在途请求时播放器内部会直接跳过，可以放心每帧调用。
func (a *App) prefetchNext(st media.Status) {
	if st.Song == nil || st.State == media.StateError {
		return
	}
	next, ok := a.queueNextFor(*st.Song)
	if !ok || next.Key() == st.Song.Key() {
		return
	}
	a.player.Prefetch(context.Background(), next)
}

// syncPlayingCover 在当前播放歌曲变化时（包括自动换源）异步拉取封面。
func (a *App) syncPlayingCover(st media.Status) tea.Cmd {
	if st.Song == nil {
		a.coverSongKey = ""
		return nil
	}
	key := st.Song.Key()
	if key == a.coverSongKey {
		// 封面可能因缓存淘汰或上次下载失败而缺失，这里顺带补拉（loadCoverCmd 自带节流）。
		return a.loadCoverCmd(*st.Song)
	}
	a.coverSongKey = key
	return a.loadCoverCmd(*st.Song)
}

func (a *App) appendQueueCmd() tea.Cmd {
	list := a.activeList()
	if list == nil {
		return nil
	}
	song, ok := list.Selected()
	if !ok {
		a.setNotice("列表为空")
		return nil
	}
	size := a.queue.Append(song)
	a.setNotice("已加入队列: " + song.Title() + "（队列 " + strconv.Itoa(size) + " 首）")
	return nil
}

func (a *App) changeVolume(delta float64) {
	volume := a.player.Volume() + delta
	a.player.SetVolume(volume)
	volume = a.player.Volume()
	_ = a.store.SetSetting("volume", strconv.FormatFloat(volume, 'f', 2, 64))
	a.setNotice("音量 " + strconv.Itoa(int(volume*100)) + "%")
}

// clampSeek 把「当前进度 + 相对偏移」钳制到 [0, duration]，纯函数便于测试。
func clampSeek(pos, delta, duration time.Duration) time.Duration {
	target := pos + delta
	if target < 0 {
		target = 0
	}
	if duration > 0 && target > duration {
		target = duration
	}
	return target
}

// seekBy 按相对时长跳转，并把当前进度反馈到底部提示。
func (a *App) seekBy(delta time.Duration) {
	st := a.player.Status()
	if st.Duration <= 0 {
		a.player.Seek(delta)
		return
	}
	target := clampSeek(st.Position, delta, st.Duration)
	a.player.SeekTo(target)
	a.setNotice("进度 " + clock(target) + " / " + clock(st.Duration))
}

func (a *App) toggleFavoriteCmd() tea.Cmd {
	song, ok := a.selectedSong()
	if !ok {
		return nil
	}
	return a.toggleFavoriteOf(song)
}

// ---- 数据加载 ----

func (a *App) runSearchCmd() tea.Cmd {
	keyword := strings.TrimSpace(a.search.input.Value())
	if keyword == "" {
		a.setNotice("请输入搜索关键词")
		return nil
	}
	a.search.keyword = keyword
	a.search.loading = true
	a.search.errs = nil
	a.rememberSearchHistory(keyword)
	historyCmd := a.saveSearchHistoryCmd(keyword)

	sourceID := ""
	if a.search.sourceIdx >= 0 && a.search.sourceIdx < len(a.sources) {
		sourceID = a.sources[a.search.sourceIdx].ID
	}
	searchCmd := func() tea.Msg {
		songs, errs, err := a.cat.Search(context.Background(), sourceID, keyword, 20)
		return searchDoneMsg{keyword: keyword, songs: songs, errs: errs, err: err}
	}
	if historyCmd == nil {
		return searchCmd
	}
	return tea.Batch(historyCmd, searchCmd)
}

func (a *App) loadRankCmd() tea.Cmd {
	if len(a.rankSources) == 0 {
		a.setNotice("当前没有支持排行榜的音乐源")
		return nil
	}
	src := a.rankSources[a.rank.srcIdx]
	a.rank.loading = true
	return func() tea.Msg {
		lists, err := a.cat.TopLists(context.Background(), src.ID)
		return rankListsMsg{sourceID: src.ID, lists: lists, err: err}
	}
}

func (a *App) loadRankSongsCmd(entry model.TopList) tea.Cmd {
	if a.rank.srcIdx >= len(a.rankSources) {
		return nil
	}
	src := a.rankSources[a.rank.srcIdx]
	a.rank.loading = true
	a.rank.listName = entry.Name
	loadSongs := func() tea.Msg {
		var (
			songs []catalog.Song
			err   error
		)
		if entry.ID == hotListID {
			songs, err = a.cat.HotSongs(context.Background(), src.ID, 50)
		} else {
			songs, err = a.cat.TopListSongs(context.Background(), src.ID, entry.ID, 100)
		}
		return rankSongsMsg{listID: entry.ID, listName: entry.Name, songs: songs, err: err}
	}
	// 榜单封面异步取回后，右栏信息头会自动从字符封面换成高清图。
	if coverCmd := a.loadChartCoverCmd(entry); coverCmd != nil {
		return tea.Batch(loadSongs, coverCmd)
	}
	return loadSongs
}

// loadChartCoverCmd 异步取回榜单封面（只在有 Cover 且还没试过时发请求）。
func (a *App) loadChartCoverCmd(entry model.TopList) tea.Cmd {
	if entry.ID == hotListID || strings.TrimSpace(entry.Cover) == "" {
		return nil
	}
	return a.loadURLCoverCmd(entry.Cover, chartCoverKey(entry))
}

func (a *App) loadLibraryCmd(kind libraryKind) tea.Cmd {
	return func() tea.Msg {
		var (
			records []store.Record
			err     error
		)
		if kind == kindHistory {
			records, err = a.store.History(200)
		} else {
			records, err = a.store.Favorites()
		}
		return libraryMsg{kind: kind, records: records, err: err}
	}
}

func (a *App) loadFavoritesCmd() tea.Cmd {
	return func() tea.Msg {
		keys, err := a.store.FavoriteKeys()
		return favoriteKeysMsg{keys: keys, err: err}
	}
}

func (a *App) ensureTabLoaded() tea.Cmd {
	switch a.tab {
	case TabDiscover:
		if !a.discover.catsLoaded && !a.discover.catsLoading {
			return a.loadDiscoverCatsCmd()
		}
	case TabSearch:
		if !a.search.hotTried {
			return a.loadSearchHotWordsCmd()
		}
	case TabRank:
		if a.needRankHint {
			a.needRankHint = false
			a.setNotice("榜单入口：3 排行 · 左栏 j/k 选榜单，右方向键或 enter 进入歌曲，enter 播放，s 换平台")
			if a.store != nil {
				_ = a.store.SetSetting("hint_rank", "1")
			}
		}
		if len(a.rank.lists) == 0 {
			return a.loadRankCmd()
		}
	case TabHistory, TabFavorites:
		// 切回历史/收藏页时重读数据库，避免显示启动时缓存的旧列表。
		if a.store == nil {
			return nil
		}
		kind := kindHistory
		if a.tab == TabFavorites {
			kind = kindFavorites
		}
		return a.loadLibraryCmd(kind)
	case TabSettings:
		return a.loadSettingsStatsCmd()
	}
	return nil
}

func (a *App) reloadCmd() tea.Cmd {
	switch a.tab {
	case TabDiscover:
		return a.loadDiscoverPlaylistsCmd()
	case TabSearch:
		return a.runSearchCmd()
	case TabRank:
		a.rank.lists = nil
		return a.loadRankCmd()
	case TabHistory:
		return a.loadLibraryCmd(kindHistory)
	case TabSettings:
		return a.loadSettingsStatsCmd()
	default:
		return a.loadLibraryCmd(kindFavorites)
	}
}

// ---- 来源选择 ----

// pickerItems 返回当前页面可选的来源，搜索页第一项是「全部来源」（idx=-1）。
// 推荐 / 排行页会把不支持该页能力的平台列在后面并标注说明，用户确认后转到搜索页使用。
func (a *App) pickerItems() []pickerItem {
	if a.tab == TabRank {
		items := make([]pickerItem, 0, len(a.sources))
		for i, src := range a.rankSources {
			items = append(items, pickerItem{id: src.ID, name: src.Name, idx: i})
		}
		for _, src := range a.sources {
			if src.HasRanking() {
				continue
			}
			note := "无榜单"
			if !src.HasDiscover() {
				note = "仅搜索"
			}
			items = append(items, pickerItem{id: src.ID, name: src.Name, idx: -1, note: note})
		}
		return items
	}
	if a.tab == TabDiscover {
		items := make([]pickerItem, 0, len(a.sources))
		for i, src := range a.discoverSources {
			items = append(items, pickerItem{id: src.ID, name: src.Name, idx: i})
		}
		for _, src := range a.sources {
			if src.HasDiscover() {
				continue
			}
			note := "无推荐"
			if !src.HasRanking() {
				note = "仅搜索"
			}
			items = append(items, pickerItem{id: src.ID, name: src.Name, idx: -1, note: note})
		}
		return items
	}
	items := make([]pickerItem, 0, len(a.sources)+1)
	items = append(items, pickerItem{name: "全部来源", idx: -1})
	for i, src := range a.sources {
		items = append(items, pickerItem{id: src.ID, name: src.Name, idx: i})
	}
	return items
}

// sourceIndexByID 返回来源在 a.sources 里的下标，找不到返回 -1。
func (a *App) sourceIndexByID(id string) int {
	for i, src := range a.sources {
		if src.ID == id {
			return i
		}
	}
	return -1
}

// pickerCursor 返回当前生效来源在选项里的下标。
func (a *App) pickerCursor() int {
	for i, it := range a.pickerItems() {
		switch a.tab {
		case TabRank:
			if it.idx == a.rank.srcIdx {
				return i
			}
		case TabDiscover:
			if it.idx == a.discover.srcIdx {
				return i
			}
		default:
			if it.idx == a.search.sourceIdx {
				return i
			}
		}
	}
	return 0
}

// openSourcePicker 打开来源选择浮层（键盘 s 或点击左栏来源卡片）。
func (a *App) openSourcePicker() {
	if a.tab != TabSearch && a.tab != TabRank && a.tab != TabDiscover {
		a.setNotice("历史 / 收藏是本地数据，没有音乐源可选")
		return
	}
	items := a.pickerItems()
	if len(items) == 0 {
		a.setNotice("当前没有可用的音乐源")
		return
	}
	a.picker.open = true
	a.picker.cursor = a.pickerCursor()
}

// handlePickerKey 处理浮层按键：j/k 移动、enter 确认、esc 取消、数字直选。
func (a *App) handlePickerKey(key string) tea.Cmd {
	items := a.pickerItems()
	if len(items) == 0 {
		a.picker.open = false
		return nil
	}
	last := len(items) - 1
	switch key {
	case "esc", "q", "s":
		a.picker.open = false
	case "j", "down":
		a.picker.cursor = clampInt(a.picker.cursor+1, 0, last)
	case "k", "up":
		a.picker.cursor = clampInt(a.picker.cursor-1, 0, last)
	case "g":
		a.picker.cursor = 0
	case "G":
		a.picker.cursor = last
	case "enter", " ":
		return a.applySourcePick(a.picker.cursor)
	default:
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			if i := int(key[0] - '1'); i <= last {
				return a.applySourcePick(i)
			}
		}
	}
	return nil
}

// applySourcePick 应用第 i 个来源并触发重新加载。
func (a *App) applySourcePick(i int) tea.Cmd {
	items := a.pickerItems()
	if i < 0 || i >= len(items) {
		return nil
	}
	a.picker.open = false
	item := items[i]

	// 推荐 / 排行页里标注了「无推荐 / 无榜单 / 仅搜索」的平台：转到搜索页并选中它。
	if a.tab != TabSearch && (a.tab == TabDiscover || a.tab == TabRank) && item.note != "" {
		idx := a.sourceIndexByID(item.id)
		if idx < 0 {
			return nil
		}
		reason := "没有推荐歌单"
		if a.tab == TabRank {
			reason = "没有排行榜"
		}
		a.search.sourceIdx = idx
		a.search.hotTried = false
		a.search.hotWords = nil
		a.search.hotLabel = ""
		a.search.focus = true
		a.search.suggestBrowsing = false
		navCmd := a.switchTab(TabSearch)
		a.setNotice(item.name + reason + "，已切到搜索页并选择该来源")
		focusCmd := a.search.input.Focus()
		var cmds []tea.Cmd
		cmds = append(cmds, navCmd, focusCmd)
		if strings.TrimSpace(a.search.input.Value()) != "" {
			cmds = append(cmds, a.runSearchCmd())
		}
		return tea.Batch(cmds...)
	}

	if a.tab == TabDiscover {
		if item.idx == a.discover.srcIdx {
			a.setNotice("推荐来源仍是「" + item.name + "」")
			return nil
		}
		a.discover = discoverPane{
			srcIdx:      clampInt(item.idx, 0, maxInt(len(a.discoverSources)-1, 0)),
			catsLoading: true,
		}
		a.clearPlaylistFilter()
		a.setNotice("推荐来源: " + item.name)
		return a.loadDiscoverCatsCmd()
	}

	if a.tab == TabRank {
		if item.idx == a.rank.srcIdx {
			a.setNotice("排行来源仍是「" + item.name + "」")
			return nil
		}
		a.rank.srcIdx = clampInt(item.idx, 0, maxInt(len(a.rankSources)-1, 0))
		a.rank.lists = nil
		a.rank.listSel, a.rank.listOff = 0, 0
		a.rank.listName = ""
		a.rank.focus = 0
		a.rank.songs.Clear()
		a.setNotice("排行来源: " + item.name)
		return a.loadRankCmd()
	}

	label := "全部来源"
	if item.idx >= 0 {
		label = item.name
	}
	return a.applySearchSource(item.idx, label)
}

// applySearchSource 在搜索页切换来源：记录选中项、重新拉取该平台热词，并刷新已有搜索。
func (a *App) applySearchSource(idx int, label string) tea.Cmd {
	a.search.sourceIdx = idx
	if label == "" {
		label = "全部来源"
	}
	a.setNotice("搜索来源: " + label)
	// 换源后重新拉取该平台的热门推荐词。
	a.search.hotTried = false
	a.search.hotWords = nil
	a.search.hotLabel = ""
	hotCmd := a.loadSearchHotWordsCmd()
	if a.search.keyword != "" {
		return tea.Batch(a.runSearchCmd(), hotCmd)
	}
	return hotCmd
}

func (a *App) deleteCmd() tea.Cmd {
	if a.searchShowingSuggestions() {
		item, ok := a.selectedSuggestion()
		if !ok {
			return nil
		}
		if item.hot {
			a.setNotice("热门推荐词不能删除，d 只删除搜索历史")
			return nil
		}
		a.search.removeHistoryItem(item.keyword)
		a.clampSuggestion()
		a.setNotice("已删除搜索历史: " + item.keyword)
		return a.deleteSearchHistoryCmd(item.keyword)
	}
	list := a.activeList()
	if list == nil {
		return nil
	}
	song, ok := list.Selected()
	if !ok {
		return nil
	}
	key := song.Key()

	switch a.tab {
	case TabHistory:
		return tea.Sequence(
			func() tea.Msg {
				if err := a.store.RemoveHistory(key); err != nil {
					return opDoneMsg{err: err}
				}
				return opDoneMsg{text: "已删除历史: " + song.Title()}
			},
			a.loadLibraryCmd(kindHistory),
		)
	case TabFavorites:
		return tea.Sequence(
			func() tea.Msg {
				if err := a.store.RemoveFavorite(key); err != nil {
					return opDoneMsg{err: err}
				}
				delete(a.favorites, key)
				return opDoneMsg{text: "已取消收藏: " + song.Title()}
			},
			a.loadLibraryCmd(kindFavorites),
		)
	}
	a.setNotice("当前列表不支持删除")
	return nil
}

func (a *App) clearCmd() tea.Cmd {
	if a.tab == TabSettings {
		return tea.Sequence(a.clearAudioCacheCmd(), a.loadSettingsStatsCmd())
	}
	if a.searchShowingSuggestions() {
		a.search.clearHistory()
		a.clampSuggestion()
		a.setNotice("已清空搜索历史")
		return a.clearSearchHistoryCmd()
	}
	if a.tab != TabHistory {
		a.setNotice("只有历史列表支持清空（c）")
		return nil
	}
	return tea.Sequence(
		func() tea.Msg {
			if err := a.store.ClearHistory(); err != nil {
				return opDoneMsg{err: err}
			}
			return opDoneMsg{text: "已清空播放历史"}
		},
		a.loadLibraryCmd(kindHistory),
	)
}

// ---- 异步结果处理 ----

func (a *App) onSearchDone(msg searchDoneMsg) (tea.Model, tea.Cmd) {
	a.search.loading = false
	if msg.err != nil {
		a.setNotice("搜索失败: " + msg.err.Error())
		return a, nil
	}
	a.search.raw = msg.songs
	a.search.errs = msg.errs
	a.applySearchSort("")
	if len(msg.songs) == 0 {
		a.setNotice("没有找到「" + msg.keyword + "」相关的歌曲")
		return a, nil
	}
	text := "「" + msg.keyword + "」找到 " + strconv.Itoa(len(msg.songs)) + " 首"
	if len(msg.errs) > 0 {
		text += "（" + strconv.Itoa(len(msg.errs)) + " 个来源暂时不可用）"
	}
	a.setNotice(text)
	return a, nil
}

func (a *App) onRankLists(msg rankListsMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		a.rank.loading = false
		a.setNotice("榜单加载失败: " + msg.err.Error())
		return a, nil
	}
	src, _ := a.cat.Source(msg.sourceID)
	entries := make([]model.TopList, 0, len(msg.lists)+1)
	if src != nil && src.HotFn != nil {
		entries = append(entries, model.TopList{
			ID: hotListID, Name: "热门单曲", Source: msg.sourceID,
			Extra: map[string]string{"group": "热门"},
		})
	}
	entries = append(entries, msg.lists...)
	if len(entries) == 0 {
		a.rank.loading = false
		a.setNotice("该来源没有可用榜单")
		return a, nil
	}
	// 接口返回的榜单按分组是交错的，这里统一重排成左栏的展示顺序，
	// 否则 listSel+1 会跳到屏幕上相隔很远的另一个分组的榜单。
	entries = groupRankEntries(entries)
	a.rank.lists = entries
	a.rank.listSel = 0
	a.rank.listOff = 0
	a.rank.focus = 0
	return a, a.loadRankSongsCmd(entries[0])
}

func (a *App) onRankSongs(msg rankSongsMsg) (tea.Model, tea.Cmd) {
	// 快速连续切换榜单时，较早发出的请求可能后返回；只接受当前选中榜单的结果。
	if a.rank.listSel >= 0 && a.rank.listSel < len(a.rank.lists) {
		if cur := a.rank.lists[a.rank.listSel].ID; cur != msg.listID {
			return a, nil
		}
	}
	a.rank.loading = false
	if msg.err != nil {
		a.setNotice("榜单歌曲加载失败: " + msg.err.Error())
		return a, nil
	}
	a.rank.songs.Set(msg.songs)
	if len(msg.songs) == 0 {
		a.setNotice("该榜单没有歌曲")
	}
	// 焦点已在歌曲栏（用户已进入该榜单）时，把它设为播放队列。
	if a.tab == TabRank && a.rank.focus == 1 {
		a.adoptQueue(&a.rank.songs)
	}
	return a, nil
}

func (a *App) onLibrary(msg libraryMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		a.setNotice("读取本地数据失败: " + msg.err.Error())
		return a, nil
	}
	songs := make([]catalog.Song, 0, len(msg.records))
	for _, record := range msg.records {
		songs = append(songs, record.Song)
	}
	if msg.kind == kindHistory {
		a.history.list.SetKeepCursor(songs, a.libraryRows())
		a.history.loading = false
	} else {
		a.favs.list.SetKeepCursor(songs, a.libraryRows())
		a.favs.loading = false
	}
	return a, nil
}

func (a *App) onFavoriteToggled(msg favoriteToggledMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		a.setNotice(msg.err.Error())
		return a, nil
	}
	key := msg.song.Key()
	if msg.added {
		a.favorites[key] = true
		a.setNotice("已收藏: " + msg.song.Title())
	} else {
		delete(a.favorites, key)
		a.setNotice("已取消收藏: " + msg.song.Title())
	}
	if a.tab == TabFavorites {
		if msg.added {
			// 新收藏排在列表最前，整表重载。
			return a, a.loadLibraryCmd(kindFavorites)
		}
		// 取消收藏就地移除，光标保持原位。
		a.favs.list.RemoveKey(key)
	}
	return a, nil
}

func (a *App) setNotice(text string) {
	a.noticeText = text
	a.noticeAt = time.Now()
}

// ---- 布局尺寸 ----

// mainHeight 返回主内容区可用的行数（侧边栏布局等于 bodyHeight，窄屏要扣掉顶部导航一行）。
func (a *App) mainHeight() int {
	if a.sidebarWidth() > 0 {
		return a.bodyHeight()
	}
	return maxInt(a.bodyHeight()-1, 1)
}

// rankHeaderRowsUsed 返回排行页右栏在歌曲列表之前多占的行数：
// 榜单信息头（封面 + 简介）加上它与列头之间的空行；没选中榜单时为 0。
func (a *App) rankHeaderRowsUsed() int {
	bodyH := a.mainHeight() - 3 // 去掉页头 1 行与面板上下边框
	if _, ok := a.rankSelectedEntry(); !ok {
		return 0
	}
	hr := rankHeaderHeight(bodyH)
	if hr == 0 {
		return 0
	}
	return hr + 1
}

// listTop 返回第一个歌曲行在屏幕上的 Y 坐标（0 基），供鼠标命中与视图渲染共用。
func (a *App) listTop() int {
	_, oy := a.mainOrigin()
	switch a.tab {
	case TabSearch:
		return oy + 6 + a.searchHeroRows() // 页头 + 输入面板 3 行 + 结果面板顶边 + 预览区 + 列头
	case TabHistory, TabFavorites:
		return oy + 3 // 页头 + 面板顶边 + 列头
	case TabRank:
		return oy + 3 + a.rankHeaderRowsUsed() // 页头 + 面板顶边 + 榜单信息头 + 列头
	default:
		return oy + 3
	}
}

// libraryRows 返回历史/收藏页可显示的歌曲行数。
func (a *App) libraryRows() int {
	return maxInt(a.mainHeight()-4, 1)
}

// listRows 返回列表可显示的歌曲行数。
func (a *App) listRows() int {
	switch a.tab {
	case TabDiscover:
		return a.discoverSongRows()
	case TabSearch:
		return maxInt(a.mainHeight()-7-a.searchHeroRows(), 1)
	case TabHistory, TabFavorites:
		return a.libraryRows()
	case TabRank:
		return maxInt(a.mainHeight()-4-a.rankHeaderRowsUsed(), 1)
	}
	return maxInt(a.mainHeight()-4, 1)
}

// playingKey 返回正在播放歌曲的键。
func (a *App) playingKey() string {
	st := a.player.Status()
	if st.Song == nil {
		return ""
	}
	return st.Song.Key()
}

func (a *App) selectedSong() (catalog.Song, bool) {
	if a.searchShowingSuggestions() {
		return catalog.Song{}, false
	}
	if a.tab == TabRank && a.rank.focus == 0 {
		return catalog.Song{}, false
	}
	list := a.activeList()
	if list == nil {
		return catalog.Song{}, false
	}
	return list.Selected()
}

func selectedKey(list *songList) string {
	if song, ok := list.Selected(); ok {
		return song.Key()
	}
	return ""
}

// ---- 排序 ----

func (a *App) cycleSortCmd(desc bool) tea.Cmd {
	if a.tab != TabSearch {
		a.setNotice("排序只在搜索结果中生效：按 1 回到搜索页")
		return nil
	}
	if len(a.search.raw) == 0 {
		a.setNotice("先搜索一次，再用 o 切换排序")
		return nil
	}

	keep := selectedKey(&a.search.list)
	if desc {
		a.search.sortDesc = !a.search.sortDesc
	} else {
		a.search.sortMode = sortMode((int(a.search.sortMode) + 1) % int(sortModeCount))
	}
	a.applySearchSort(keep)
	a.setNotice("排序：" + a.search.sortMode.Label() + a.search.sortMode.Arrow(a.search.sortDesc) +
		"（o 换字段 · O 换方向）")
	return nil
}

// applySearchSort 重排搜索结果，光标尽量停在原来那首歌上。
func (a *App) applySearchSort(keepKey string) {
	songs := sortSongs(a.search.raw, a.search.sortMode, a.search.sortDesc)
	a.search.list.Set(songs)
	if keepKey == "" {
		return
	}
	for i, song := range songs {
		if song.Key() == keepKey {
			a.search.list.MoveTo(i, a.listRows())
			return
		}
	}
}

// ---- 二级页：歌曲详情 ----

func (a *App) openDetailCmd() tea.Cmd {
	song, ok := a.selectedSong()
	if !ok {
		a.setNotice("先选中一首歌（j/k 或鼠标点击），再按 i 看详情")
		return nil
	}

	a.now.open = false
	a.detail.open = true
	a.detail.song = song
	a.detail.scroll = 0
	a.detail.errMsg = ""
	a.detail.timeline = nil
	a.detail.parsed = false
	a.detail.follow = true
	if text, cached := a.lyricsCache[song.Key()]; cached {
		a.detail.lyrics = text
		a.detail.loading = false
		// 缓存命中时直接把歌词定位到当前句。
		a.syncDetailFollow(a.player.Status())
		return a.loadCoverCmd(song)
	}
	a.detail.lyrics = ""
	a.detail.loading = true
	return tea.Batch(a.loadLyricsCmd(song), a.loadCoverCmd(song))
}

func (a *App) loadLyricsCmd(song catalog.Song) tea.Cmd {
	return func() tea.Msg {
		text, err := a.cat.Lyrics(context.Background(), song)
		return lyricsMsg{key: song.Key(), text: text, err: err}
	}
}

func (a *App) onLyrics(msg lyricsMsg) (tea.Model, tea.Cmd) {
	if a.detail.open && a.detail.song.Key() == msg.key {
		a.detail.loading = false
		if msg.err != nil {
			a.detail.errMsg = msg.err.Error()
		} else {
			a.detail.lyrics = msg.text
			a.detail.timeline = lyricTimeline(msg.text)
			a.detail.parsed = true
			// 歌词到达后立即定位到当前句。
			a.syncDetailFollow(a.player.Status())
		}
	}
	if a.now.open && a.now.song.Key() == msg.key {
		a.now.loading = false
		if msg.err != nil {
			a.now.errMsg = msg.err.Error()
		} else {
			a.now.raw = msg.text
			a.now.timeline = lyricTimeline(msg.text)
		}
	}
	if msg.err == nil {
		a.lyricsCache[msg.key] = msg.text
	}
	return a, nil
}

func (a *App) handleDetailKey(key string) tea.Cmd {
	switch key {
	case "esc", "backspace", "i", "q":
		a.detail.open = false
	case "enter", "p":
		return a.startPlay(a.detail.song)
	case " ", "space":
		a.player.Toggle()
	case "f":
		return a.toggleFavoriteOf(a.detail.song)
	case "a":
		size := a.queue.Append(a.detail.song)
		a.setNotice("已加入队列：" + a.detail.song.Title() + "（队列 " + strconv.Itoa(size) + " 首）")
	case "j", "down":
		a.detail.follow = false
		a.detail.scroll++
	case "k", "up":
		a.detail.follow = false
		a.detail.scroll--
	case "pgdown", "ctrl+d":
		a.detail.follow = false
		a.detail.scroll += 6
	case "pgup", "ctrl+u":
		a.detail.follow = false
		a.detail.scroll -= 6
	case "g", "home":
		// g 重新开启跟随；当前没在播放这首歌时回到首行。
		a.detail.follow = true
		a.detail.scroll = 0
		a.syncDetailFollow(a.player.Status())
	case "G", "end":
		a.detail.follow = false
		a.detail.scroll = 1 << 20
	case "[", "left", "h":
		a.seekBy(-5 * time.Second)
	case "]", "right", "l":
		a.seekBy(5 * time.Second)
	case "-", "_":
		a.changeVolume(-0.05)
	case "=", "+":
		a.changeVolume(0.05)
	case "?":
		a.showHelp = true
	}
	return nil
}

// toggleFavoriteOf 对指定歌曲切换收藏状态。
func (a *App) toggleFavoriteOf(song catalog.Song) tea.Cmd {
	return func() tea.Msg {
		added, err := a.store.ToggleFavorite(song)
		return favoriteToggledMsg{song: song, added: added, err: err}
	}
}
