package ui

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"music_demo/internal/media"
)

// dirStats 是某个缓存目录的文件数与占用大小。
type dirStats struct {
	Dir   string
	Files int
	Bytes int64
}

// settingsStatsMsg 设置页的缓存统计加载完成。
type settingsStatsMsg struct {
	audio  media.CacheStats
	covers dirStats
}

// coverCacheClearedMsg 通知界面封面缓存已经清空，需要重置内存里的封面图。
type coverCacheClearedMsg struct{}

func scanDirStats(dir string) dirStats {
	st := dirStats{Dir: dir}
	if dir == "" {
		return st
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return st
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		st.Files++
		st.Bytes += info.Size()
	}
	return st
}

func clearDirFiles(dir string) error {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("删除 %s 失败: %w", entry.Name(), err)
		}
	}
	return firstErr
}

// loadSettingsStatsCmd 读取音频缓存与封面缓存的占用情况。
func (a *App) loadSettingsStatsCmd() tea.Cmd {
	return func() tea.Msg {
		var msg settingsStatsMsg
		if cp, ok := a.player.(interface {
			CacheStats() (media.CacheStats, error)
		}); ok {
			if stats, err := cp.CacheStats(); err == nil {
				msg.audio = stats
			}
		}
		if msg.audio.Dir == "" {
			if cp, ok := a.player.(interface{ CacheDir() string }); ok {
				msg.audio.Dir = cp.CacheDir()
				msg.audio.MaxKeep = 30
			}
		}
		msg.covers = scanDirStats(a.coverDir)
		return msg
	}
}

// clearAudioCacheCmd 清空音频缓存。
func (a *App) clearAudioCacheCmd() tea.Cmd {
	return func() tea.Msg {
		if cp, ok := a.player.(interface{ ClearAudioCache() error }); ok {
			if err := cp.ClearAudioCache(); err != nil {
				return opDoneMsg{err: fmt.Errorf("清空音频缓存失败: %w", err)}
			}
		}
		return opDoneMsg{text: "已清空音频缓存"}
	}
}

// clearCoverCacheCmd 清空封面磁盘缓存。
func (a *App) clearCoverCacheCmd() tea.Cmd {
	dir := a.coverDir
	return func() tea.Msg {
		if err := clearDirFiles(dir); err != nil {
			return opDoneMsg{err: fmt.Errorf("清空封面缓存失败: %w", err)}
		}
		return coverCacheClearedMsg{}
	}
}

// resetCoverCache 在封面缓存被清空后重置内存状态，后续 tick 会重新按需下载封面。
func (a *App) resetCoverCache() {
	a.coverImages = map[string]image.Image{}
	a.coverLines = map[string][]string{}
	a.coverTried = map[string]bool{}
	a.coverFailAt = map[string]time.Time{}
	a.visibleCovers = nil
}

const (
	settingsItemMode = iota
	settingsItemClearAudio
	settingsItemClearCover
	settingsItemCount
)

// setStreaming 设置播放模式并写入本地配置。
func (a *App) setStreaming(on bool) tea.Cmd {
	if a.streaming == on {
		return nil
	}
	a.streaming = on
	if sp, ok := a.player.(interface{ SetStreaming(bool) }); ok {
		sp.SetStreaming(a.streaming)
	}
	if a.store != nil {
		value := "0"
		if a.streaming {
			value = "1"
		}
		_ = a.store.SetSetting("streaming", value)
	}
	if a.streaming {
		a.setNotice("播放模式：流式播放（边下边播）")
	} else {
		a.setNotice("播放模式：缓存优先（完整下载后播放）")
	}
	return nil
}

// toggleStreaming 在流式播放与缓存优先之间切换。
func (a *App) toggleStreaming() tea.Cmd {
	return a.setStreaming(!a.streaming)
}

func (a *App) moveSettingsCursor(delta int) {
	if a.settingsCursor < 0 || a.settingsCursor >= settingsItemCount {
		a.settingsCursor = 0
	}
	// 移动选择即放弃尚未确认的清空操作。
	a.settingsConfirm = false
	a.settingsCursor = clampInt(a.settingsCursor+delta, 0, settingsItemCount-1)
}

// activateSettingsItem 执行当前选中的设置项。
// 播放模式直接切换；清空缓存第一次只进入确认态，再次激活才真正执行。
func (a *App) activateSettingsItem() tea.Cmd {
	switch a.settingsCursor {
	case settingsItemMode:
		a.settingsConfirm = false
		return a.toggleStreaming()
	case settingsItemClearAudio:
		if !a.settingsConfirm {
			a.settingsConfirm = true
			return nil
		}
		a.settingsConfirm = false
		return a.clearCmd()
	case settingsItemClearCover:
		if !a.settingsConfirm {
			a.settingsConfirm = true
			return nil
		}
		a.settingsConfirm = false
		return a.clearCoverCacheCmd()
	}
	return nil
}

// handleSettingsKey 处理设置页按键：
//   - ↑/↓（或 k/j）、g/G 移动选择项，移动即取消确认；
//   - ←/→ 仅在「播放模式」上切换流式 / 缓存优先；
//   - enter 激活：模式直接切换，清空缓存需二次确认；
//   - 确认态下 enter / y 执行清空，esc / n 或任意其它键取消确认；
//   - c / C 只负责定位到对应清空项并进入确认态，不再立即删除；
//   - 空格不在这里处理，始终留给全局的播放 / 暂停。
func (a *App) handleSettingsKey(key string) (bool, tea.Cmd) {
	if a.settingsConfirm {
		switch key {
		case "enter", "y":
			return true, a.activateSettingsItem()
		case "esc", "n":
			a.settingsConfirm = false
			return true, nil
		}
		// 确认态是临时状态：任何其它按键先取消，再按常规逻辑处理。
		a.settingsConfirm = false
	}
	switch key {
	case "up", "k":
		a.moveSettingsCursor(-1)
		return true, nil
	case "down", "j":
		a.moveSettingsCursor(1)
		return true, nil
	case "g", "home":
		a.settingsCursor = 0
		return true, nil
	case "G", "end":
		a.settingsCursor = settingsItemCount - 1
		return true, nil
	case "left":
		if a.settingsCursor == settingsItemMode {
			return true, a.setStreaming(true)
		}
		return true, nil
	case "right":
		if a.settingsCursor == settingsItemMode {
			return true, a.setStreaming(false)
		}
		return true, nil
	case "enter":
		return true, a.activateSettingsItem()
	case "c":
		// 旧版 c 会立即清空音频缓存；现在只选中并进入确认态，仍需 enter 确认。
		a.settingsCursor = settingsItemClearAudio
		a.settingsConfirm = true
		return true, nil
	case "C":
		a.settingsCursor = settingsItemClearCover
		a.settingsConfirm = true
		return true, nil
	case "r":
		return true, a.loadSettingsStatsCmd()
	}
	return false, nil
}

func formatSize(n int64) string {
	if n <= 0 {
		return "0B"
	}
	const unit = 1024
	if n < unit {
		return strconv.FormatInt(n, 10) + "B"
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 3; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(n)/float64(div), "KMGT"[exp])
}

// selectedSettingsRow 渲染设置页里被选中的整行。
func (a *App) selectedSettingsRow(text string, width int) string {
	text = truncate(text, width)
	return paint(padRight(text, width), colorSelText, true, colorSelect, true)
}

// settingsHeaderHints 返回设置页标题栏右侧的当前操作提示。
func (a *App) settingsHeaderHints() string {
	if a.settingsConfirm {
		return styleAccent.Render("enter 确认清空") + styleFaint.Render(" · esc 取消") + " "
	}
	if a.width < 60 {
		return styleMuted.Render("↑/↓ 选择") + styleFaint.Render(" · enter 确定") + " "
	}
	if a.settingsCursor == settingsItemMode {
		return styleMuted.Render("↑/↓ 选择") + styleFaint.Render("  ←/→ 切换播放 · enter 切换 · r 刷新") + " "
	}
	return styleMuted.Render("↑/↓ 选择") + styleFaint.Render("  enter 清空（需确认） · r 刷新") + " "
}

// viewSettings 渲染设置页：
//   - ↑/↓（或 k/j）选择三个设置项，光标所在整行高亮；
//   - 播放模式用一个选择行展示「● 流式播放 / ○ 缓存优先」，←/→ 或 enter 切换；
//   - 清空缓存是危险操作：enter 第一次只进入红色确认态，再次 enter / y 才执行，esc / n 取消；
//   - 空格不再触发设置项，始终是全局的播放 / 暂停。
func (a *App) viewSettings(w, h int) string {
	lines := make([]string, 0, h)
	lines = append(lines, a.viewPageHeader("设置", "播放器与缓存管理", a.settingsHeaderHints(), w))
	remaining := h - 1
	if remaining < 2 {
		return strings.Join(lines, "\n")
	}
	innerW := maxInt(w-2, 1)
	labelW := textWidth("播放模式")
	valueW := maxInt(innerW-labelW-3, 6)

	// —— 播放 ——
	streamText, cacheText := "流式播放", "缓存优先"
	streamMark, cacheMark := "○ ", "○ "
	if a.streaming {
		streamMark = "● "
	} else {
		cacheMark = "● "
	}
	modeText := streamMark + streamText + "    " + cacheMark + cacheText
	modePlain := " " + padRight("播放模式", labelW) + "  " + modeText
	modeHint := "   ←/→ 或 enter 切换"
	showModeHint := textWidth(modePlain+modeHint) <= innerW
	playRows := make([]string, 0, 3)
	if a.settingsCursor == settingsItemMode {
		plain := modePlain
		if showModeHint {
			plain += modeHint
		}
		playRows = append(playRows, a.selectedSettingsRow(plain, innerW))
	} else {
		streamStyle, cacheStyle := styleMuted, styleMuted
		if a.streaming {
			streamStyle = styleAccent
		} else {
			cacheStyle = styleAccent
		}
		row := " " + styleColHead.Render(padRight("播放模式", labelW)) + "  " +
			streamStyle.Render(streamMark+streamText) + "    " + cacheStyle.Render(cacheMark+cacheText)
		if showModeHint {
			row += styleFaint.Render(modeHint)
		}
		playRows = append(playRows, row)
	}
	desc := "边下边播，同时写入缓存"
	if !a.streaming {
		desc = "完整下载后播放，缓存优先"
	}
	playRows = append(playRows, " "+styleColHead.Render(padRight("当前方式", labelW))+"  "+
		styleText.Render(truncate(desc, valueW)))
	volume := "—"
	if a.player != nil {
		volume = strconv.Itoa(int(a.player.Volume()*100+0.5)) + "%"
	}
	playRows = append(playRows, " "+styleColHead.Render(padRight("音量", labelW))+"  "+
		styleText.Render(volume)+styleFaint.Render("   可用 - / = 调节"))

	// 清空缓存的确认行：红底白字，提示必须再确认一次。
	confirmRow := func(action string, files int, size string) string {
		text := " enter 再次确认" + action + " · esc 取消"
		if extra := fmt.Sprintf("（%d 个文件 · %s）", files, size); textWidth(text+extra) <= innerW {
			text += extra
		}
		return paint(padRight(truncate(text, innerW), innerW), colorOnAccent, true, colorRed, true)
	}
	actionRow := func(cursor int, label, detail, action string, files int, size string) string {
		if a.settingsCursor != cursor {
			return " " + styleMuted.Render(label) + styleFaint.Render("   "+detail)
		}
		if a.settingsConfirm {
			return confirmRow(action, files, size)
		}
		return a.selectedSettingsRow("▌ "+label+"   enter 查看确认", innerW)
	}

	audio := a.cacheStats
	audioDir := audio.Dir
	if audioDir == "" {
		audioDir = "（尚未加载）"
	}
	audioRight := fmt.Sprintf("%d 个 · %s", audio.Files, formatSize(audio.Bytes))
	audioRows := []string{
		" " + styleColHead.Render(padRight("缓存目录", labelW)) + "  " + styleText.Render(truncate(audioDir, valueW)),
		" " + styleColHead.Render(padRight("占用", labelW)) + "  " + styleMuted.Render(
			truncate(fmt.Sprintf("%d 个文件 · %s · 最多保留 %d 首", audio.Files, formatSize(audio.Bytes), audio.MaxKeep), valueW)),
		actionRow(settingsItemClearAudio, "清空音频缓存", "不影响播放历史与收藏", "清空音频缓存", audio.Files, formatSize(audio.Bytes)),
	}

	cover := a.coverStats
	coverDir := cover.Dir
	if coverDir == "" {
		coverDir = "（未启用）"
	}
	coverRight := fmt.Sprintf("%d 个 · %s", cover.Files, formatSize(cover.Bytes))
	coverRows := []string{
		" " + styleColHead.Render(padRight("缓存目录", labelW)) + "  " + styleText.Render(truncate(coverDir, valueW)),
		" " + styleColHead.Render(padRight("占用", labelW)) + "  " + styleMuted.Render(
			truncate(fmt.Sprintf("%d 个文件 · %s", cover.Files, formatSize(cover.Bytes)), valueW)),
		actionRow(settingsItemClearCover, "清空封面缓存", "下次显示时重新下载", "清空封面缓存", cover.Files, formatSize(cover.Bytes)),
	}

	addPanel := func(title, right string, rows []string, desired int, focused bool) {
		if remaining < 3 {
			return
		}
		panelH := desired
		if panelH > remaining {
			panelH = remaining
		}
		lines = append(lines, panelLines(title, right, rows, w, panelH, focused)...)
		remaining -= panelH
	}
	addPanel("播放", "", playRows, 5, a.settingsCursor == settingsItemMode)
	addPanel("音频缓存", audioRight, audioRows, 5, a.settingsCursor == settingsItemClearAudio)
	addPanel("封面缓存", coverRight, coverRows, 5, a.settingsCursor == settingsItemClearCover)
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}
