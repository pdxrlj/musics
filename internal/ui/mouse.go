package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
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

// rankLeftWidth 返回排行页左栏宽度，渲染与鼠标命中共用。
func (a *App) rankLeftWidth() int {
	w := a.width - 2
	leftW := clampInt(w/4, 18, 26)
	if w-leftW-1 < 24 {
		leftW = 14
	}
	return leftW
}

// rankListTop 返回排行页榜单目录第一行的屏幕 Y 坐标。
func (a *App) rankListTop() int { return 2 + rankHeaderRows }

// rankSourceTop 返回排行页左栏来源卡片（可点击换源）的第一行。
func (a *App) rankSourceTop() int { return 2 }

// handleMouse 处理鼠标事件：标签、列表行、播放条、拖动跳转、滚轮。
func (a *App) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	// 鼠标操作也算一次新的交互，打断 esc 的退出确认。
	a.escAt = time.Time{}

	// 拖动中：按住左键在进度条上移动就持续跳转，松手结束。
	if msg.Action == tea.MouseActionMotion && a.drag != nil {
		a.seekToBar(a.drag.bar, msg.X)
		return a, nil
	}
	if msg.Action == tea.MouseActionRelease {
		a.drag = nil
		return a, nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if a.picker.open {
			return a, a.handlePickerKey("k")
		}
		if a.now.open {
			return a, a.handleNowKey("k")
		}
		return a, a.scrollBy(-3)
	case tea.MouseButtonWheelDown:
		if a.picker.open {
			return a, a.handlePickerKey("j")
		}
		if a.now.open {
			return a, a.handleNowKey("j")
		}
		return a, a.scrollBy(3)
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return a, nil
	}

	// 来源浮层在最上层：点选项直接确认，点别处关闭。
	if a.picker.open {
		if idx := msg.Y - a.picker.geom.top; a.picker.geom.count > 0 && idx >= 0 && idx < a.picker.geom.count {
			return a, a.applySourcePick(idx)
		}
		a.picker.open = false
		return a, nil
	}

	// 顶栏标签
	if msg.Y == 0 {
		_, spans := a.headerLayout()
		for _, span := range spans {
			if msg.X >= span.x0 && msg.X <= span.x1 {
				if a.tab == span.tab {
					return a, nil
				}
				a.detail.open = false
				a.now.open = false
				a.showError = false
				return a, a.switchTab(span.tab)
			}
		}
		return a, nil
	}

	// 播放条：信息行切换播放/暂停，进度条行按下即跳转并开始拖动。
	bodyH := a.bodyHeight()
	switch {
	case a.nowBar.hit(msg.X, msg.Y) || a.bottomBar.hit(msg.X, msg.Y):
		bar := a.nowBar
		if a.bottomBar.hit(msg.X, msg.Y) {
			bar = a.bottomBar
		}
		a.drag = &dragState{bar: bar}
		a.seekToBar(bar, msg.X)
		return a, nil
	case msg.Y == bodyH+2:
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

	// 排行页左栏：点来源卡片换源，点榜单切换
	if a.tab == TabRank && msg.X < a.rankLeftWidth() {
		switch {
		case msg.Y >= a.rankListTop():
			a.clickRankList(msg.Y)
		case msg.Y >= a.rankSourceTop():
			a.openSourcePicker()
		}
		return a, nil
	}

	// 搜索页来源卡片：点封面直接打开来源选择
	if a.tab == TabSearch && msg.Y >= 3 && msg.Y < 3+searchCoverH && msg.X <= searchCoverW+1 {
		a.openSourcePicker()
		return a, nil
	}

	// 歌曲列表
	row := msg.Y - a.listTop()
	if row < 0 || row >= a.listRows() {
		return a, nil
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

// clickRankList 点击排行页左栏的某个榜单。
func (a *App) clickRankList(y int) {
	visible := a.bodyHeight() - 2 - rankHeaderRows
	start, _ := a.rank.rankWindow(visible)
	index := start + (y - a.rankListTop())
	if index < 0 || index >= len(a.rank.lists) {
		return
	}
	if index == a.rank.listSel {
		a.rank.focus = 1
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
