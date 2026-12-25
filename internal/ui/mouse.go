package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// mouseState 记录上一次点击，用于识别双击。
type mouseState struct {
	lastAt  time.Time
	lastRow int
}

// barHit 是一条进度条在整屏里的位置（0 基行号与起止列），渲染时登记、鼠标命中时用。
type barHit struct {
	row, x0, x1 int
}

// hit 判断一次点击是否落在这条进度条上。
func (b barHit) hit(x, y int) bool {
	return b.row > 0 && y == b.row && x >= b.x0 && x <= b.x1
}

// dragState 是一次拖动进度条的会话：记住拖的是哪条，移动事件就持续跳转。
type dragState struct {
	bar barHit
}

const doubleClickWindow = 400 * time.Millisecond

// handleMouse 处理鼠标事件：导航、列表行、播放条、拖动跳转、滚轮。
func (a *App) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	// 鼠标操作也算一次新的交互，打断 esc 的退出确认。
	a.escAt = time.Time{}

	switch m := msg.(type) {
	case tea.MouseMotionMsg:
		// 拖动中：按住左键在进度条上移动就持续跳转，松手结束。
		if a.drag != nil {
			a.seekToBar(a.drag.bar, m.X)
		}
		return a, nil
	case tea.MouseReleaseMsg:
		a.drag = nil
		return a, nil
	case tea.MouseWheelMsg:
		return a.handleWheel(m.Button)
	case tea.MouseClickMsg:
		if m.Button != tea.MouseLeft {
			return a, nil
		}
		return a.handleClick(m.X, m.Y)
	}
	return a, nil
}

// handleWheel 处理滚轮：浮层里滚动光标，列表里滚动三行。
func (a *App) handleWheel(button tea.MouseButton) (tea.Model, tea.Cmd) {
	switch button {
	case tea.MouseWheelUp:
		if a.isWheelRepeatThrottled("wheelup") {
			return a, nil
		}
		if a.picker.open {
			return a, a.handlePickerKey("k")
		}
		if a.accounts.open {
			return a, a.handleAccountsKey("k")
		}
		if a.now.open {
			return a, a.handleNowKey("k")
		}
		return a, a.scrollBy(-3)
	case tea.MouseWheelDown:
		if a.isWheelRepeatThrottled("wheeldown") {
			return a, nil
		}
		if a.picker.open {
			return a, a.handlePickerKey("j")
		}
		if a.accounts.open {
			return a, a.handleAccountsKey("j")
		}
		if a.now.open {
			return a, a.handleNowKey("j")
		}
		return a, a.scrollBy(3)
	}
	return a, nil
}

// handleClick 处理左键点击。
func (a *App) handleClick(x, y int) (tea.Model, tea.Cmd) {
	a.navFocus = false
	if a.accounts.open {
		return a, nil
	}

	// 来源浮层在最上层：点选项直接确认，点别处关闭。
	if a.picker.open {
		idx := a.picker.geom.start + (y - a.picker.geom.top)
		if a.picker.geom.count > 0 && idx >= 0 && idx < a.picker.geom.start+a.picker.geom.count {
			return a, a.applySourcePick(idx)
		}
		a.picker.open = false
		return a, nil
	}
	// 侧栏 / 顶栏的账号入口：点击直接打开扫码登录浮层。
	if a.accountHitOK && a.accountHit.hit(x, y) {
		return a, a.openAccounts()
	}

	bodyH := a.bodyHeight()
	// 导航（侧边栏或窄屏顶部标签）
	for _, span := range a.navSpans() {
		if !span.hit(x, y) {
			continue
		}
		if a.tab == span.tab {
			return a, nil
		}
		a.detail.open = false
		a.now.open = false
		a.showError = false
		return a, a.switchTab(span.tab)
	}
	if sw := a.sidebarWidth(); sw > 0 && x < sw-1 {
		// 侧边栏底部的「正在播放」卡片：点击打开全屏播放页。
		if y >= sidebarNavTop+len(tabTitles) && y >= bodyH-6 {
			return a, a.openNowPlaying()
		}
		if y < sidebarNavTop+len(tabTitles) {
			// 点在侧边栏空白处，不往下穿透。
			return a, nil
		}
	}

	// 播放条：进度条行按下即跳转并开始拖动，控制条行点击切换播放/暂停。
	switch {
	case a.nowBar.hit(x, y) || a.bottomBar.hit(x, y):
		bar := a.nowBar
		if a.bottomBar.hit(x, y) {
			bar = a.bottomBar
		}
		a.drag = &dragState{bar: bar}
		a.seekToBar(bar, x)
		return a, nil
	case y == bodyH+1:
		a.player.Toggle()
		return a, nil
	}

	if a.showError || a.showHelp {
		if a.showError {
			a.showError = false
			return a, nil
		}
		a.showHelp = false
		return a, nil
	}
	if a.detail.open {
		return a, nil
	}
	// 播放页上点内容区任意位置返回列表，进度条的命中已在上面处理。
	if a.now.open {
		a.now.open = false
		a.drag = nil
		return a, nil
	}

	// 推荐页：三栏各自响应点击，左栏顶部封面与「s 换源」打开来源选择。
	if a.tab == TabDiscover {
		return a.handleDiscoverMouse(x, y)
	}

	// 排行页：页头来源胶囊换源，左栏榜单目录选榜，右栏列表选歌。
	if a.tab == TabRank {
		for _, chip := range a.rankGeom.chips {
			if y == chip.y && x >= chip.x0 && x <= chip.x1 {
				return a, a.applySourcePick(chip.idx)
			}
		}
		g := a.rankGeom
		if g.listN > 0 && x >= g.listX0 && x <= g.listX1 &&
			y >= g.listY0 && y < g.listY0+g.listN {
			row := y - g.listY0
			if row >= 0 && row < len(g.listRowIdx) {
				if idx := g.listRowIdx[row]; idx >= 0 {
					a.clickRankEntry(idx)
				}
			}
			return a, nil
		}
	}

	// 搜索页建议列表：点某一行直接按该关键词搜索。
	if a.tab == TabSearch {
		if a.searchShowingSuggestions() {
			g := a.search.suggestGeom
			row := y - g.y0
			if g.count > 0 && x >= g.x0 && x <= g.x1 && row >= 0 && row < g.count {
				return a, a.clickSuggestionRow(row)
			}
			if row >= 0 {
				return a, nil
			}
		}
		if x0, x1, y0, y1, ok := a.searchHeroRect(); ok &&
			x >= x0 && x <= x1 && y >= y0 && y <= y1 {
			a.openSourcePicker()
			return a, nil
		}
	}

	// 歌曲列表
	row := y - a.listTop()
	if row < 0 || row >= a.listRows() {
		return a, nil
	}
	if a.tab == TabRank {
		a.rank.focus = 1
		cmd := a.clickSongRow(row)
		// 点进榜单歌曲列表：把该榜单设为播放队列。
		a.adoptQueue(&a.rank.songs)
		return a, cmd
	}
	return a, a.clickSongRow(row)
}

// scrollBy 滚动当前列表或详情页歌词。
func (a *App) scrollBy(delta int) tea.Cmd {
	if a.detail.open {
		a.detail.scroll += delta
		if a.detail.scroll < 0 {
			a.detail.scroll = 0
		}
		return nil
	}
	return a.moveCursor(delta)
}

// clickSongRow 选中第 row 行（相对可见区），双击进入详情。
func (a *App) clickSongRow(row int) tea.Cmd {
	list := a.activeList()
	if list == nil || len(list.songs) == 0 {
		return nil
	}
	index := list.offset + row
	if index >= len(list.songs) {
		return nil
	}
	list.MoveTo(index, a.listRows())

	now := time.Now()
	double := now.Sub(a.mouse.lastAt) < doubleClickWindow && a.mouse.lastRow == index
	a.mouse.lastAt, a.mouse.lastRow = now, index
	if double {
		return a.openDetailCmd()
	}
	return nil
}

// clickRankEntry 点击排行页左栏的某个榜单条目。
func (a *App) clickRankEntry(index int) {
	if index < 0 || index >= len(a.rank.lists) {
		return
	}
	if index == a.rank.listSel {
		a.enterRankSongs()
		return
	}
	a.rank.listSel = index
	a.rank.focus = 0
	_ = a.loadRankSongsCmd(a.rank.lists[index])
}

// barSeekTarget 把鼠标列映射成进度条上的目标时间，纯函数便于测试。
// 时长未知或区间退化时返回 ok=false。
func barSeekTarget(bar barHit, x int, duration time.Duration) (time.Duration, bool) {
	if duration <= 0 || bar.x1 <= bar.x0 {
		return 0, false
	}
	x = clampInt(x, bar.x0, bar.x1)
	ratio := float64(x-bar.x0) / float64(bar.x1-bar.x0)
	return time.Duration(ratio * float64(duration)), true
}

// seekToBar 按鼠标列在进度条区间内的比例跳转，拖动过程中反复调用。
func (a *App) seekToBar(bar barHit, x int) {
	target, ok := barSeekTarget(bar, x, a.player.Status().Duration)
	if !ok {
		return
	}
	a.player.SeekTo(target)
	a.setNotice("跳转到 " + clock(target))
}
