package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// TestSettingsPageShowsCacheInfo 校验设置页展示播放模式与缓存统计。
func TestSettingsPageShowsCacheInfo(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSettings
	app.streaming = true
	app.cacheStats = media.CacheStats{Dir: `C:\tmp\audio`, Files: 3, Bytes: 2048, MaxKeep: 30}
	app.coverStats = dirStats{Dir: `C:\tmp\covers`, Files: 5, Bytes: 4096}
	app.loadSettingsStatsCmd()()

	out := app.viewContent()
	for _, want := range []string{"设置", "流式播放", "缓存优先", "音频缓存", "封面缓存", "3 个文件", "2.0KB", "5 个文件", "4.0KB", "30"} {
		if !strings.Contains(out, want) {
			t.Fatalf("设置页缺少 %q:\n%s", want, out)
		}
	}
	for i, line := range strings.Split(out, "\n") {
		if w := styledWidth(line); w > app.width {
			t.Fatalf("第 %d 行宽度 %d 超过 %d", i+1, w, app.width)
		}
	}
}

// TestSettingsPageFitsSmallTerminals 校验不同尺寸下设置页不越界、行数正确。
func TestSettingsPageFitsSmallTerminals(t *testing.T) {
	for _, size := range [][2]int{{120, 36}, {80, 24}, {64, 22}, {50, 18}, {40, 15}} {
		app := newTestApp(t)
		app.width, app.height = size[0], size[1]
		app.tab = TabSettings
		app.cacheStats = media.CacheStats{Dir: strings.Repeat("a", 80), Files: 3, Bytes: 2048, MaxKeep: 30}
		app.coverStats = dirStats{Dir: strings.Repeat("b", 80), Files: 5, Bytes: 4096}

		lines := strings.Split(app.viewContent(), "\n")
		if len(lines) != app.height {
			t.Fatalf("%dx%d 行数应为 %d，实际 %d", size[0], size[1], app.height, len(lines))
		}
		for i, line := range lines {
			if w := styledWidth(line); w > app.width {
				t.Fatalf("%dx%d 第 %d 行宽度 %d 超过 %d：%q", size[0], size[1], i+1, w, app.width, line)
			}
		}
	}
}

// TestSettingsToggleStreamingPersists 校验 enter / 空格切换播放模式并写入设置。
func TestSettingsToggleStreamingPersists(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSettings
	if !app.streaming {
		t.Fatal("默认应启用流式播放")
	}
	app.enterPressed()
	if app.streaming {
		t.Fatal("enter 应切换到缓存优先")
	}
	if got := app.store.Setting("streaming"); got != "0" {
		t.Fatalf("设置应持久化为 0，实际 %q", got)
	}
	if !strings.Contains(app.noticeText, "缓存优先") {
		t.Fatalf("切换后应有提示，实际 %q", app.noticeText)
	}
	app.enterPressed()
	if !app.streaming {
		t.Fatal("再次 enter 应切回流式播放")
	}
	if got := app.store.Setting("streaming"); got != "1" {
		t.Fatalf("设置应持久化为 1，实际 %q", got)
	}
}

// TestSettingsClearAudioCache 校验设置页 c 清空音频缓存并刷新统计。
func TestSettingsClearAudioCache(t *testing.T) {
	dir := t.TempDir()
	cache, err := media.NewCache(dir, 5)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.mp3"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t)
	app.player = media.NewPlayer(catalog.New(), cache, 0.5)
	app.tab = TabSettings
	app.Update(app.loadSettingsStatsCmd()())
	if app.cacheStats.Files != 1 || app.cacheStats.Bytes != 3 {
		t.Fatalf("统计应显示 1 个文件 3 字节，实际 %+v", app.cacheStats)
	}

	cmd := app.clearCmd()
	if cmd == nil {
		t.Fatal("设置页按 c 应返回清缓存命令")
	}
	runBatchMsgs(t, app, cmd)
	if stats, _ := cache.Stats(); stats.Files != 0 {
		t.Fatalf("清空后缓存目录应无文件，实际 %+v", stats)
	}
	if app.cacheStats.Files != 0 {
		t.Fatalf("界面统计应刷新为 0，实际 %+v", app.cacheStats)
	}
	if !strings.Contains(app.noticeText, "已清空音频缓存") {
		t.Fatalf("清空后应有提示，实际 %q", app.noticeText)
	}
}

// TestSettingsClearCoverCache 校验设置页 C 清空封面缓存并重置内存封面。
func TestSettingsClearCoverCache(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSettings
	app.coverDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(app.coverDir, "a.jpg"), []byte("img"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.coverImages["k"] = shotCoverArt(10, 10, 1)
	app.coverTried["k"] = true
	app.coverStats = scanDirStats(app.coverDir)

	// C 只定位到清空封面缓存并进入确认态，不应立即删除文件。
	_, cmd := app.handleKey(runeKey('C'))
	if cmd != nil {
		t.Fatal("C 只应进入确认态，不应立即返回清空命令")
	}
	if app.settingsCursor != settingsItemClearCover || !app.settingsConfirm {
		t.Fatalf("C 应选中封面缓存项并等待确认: cursor=%d confirm=%v", app.settingsCursor, app.settingsConfirm)
	}
	if entries, _ := os.ReadDir(app.coverDir); len(entries) != 1 || len(app.coverImages) != 1 {
		t.Fatal("确认前不应删除封面缓存或重置内存封面")
	}
	if !strings.Contains(app.statusHint(), "确认清空") {
		t.Fatalf("确认态状态栏应提示确认清空，实际 %q", app.statusHint())
	}
	// 第二次 enter 才真正执行。
	_, cmd = app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("确认后按 enter 应返回清空封面缓存命令")
	}
	if app.settingsConfirm {
		t.Fatal("执行清空后应退出确认态")
	}
	_, next := app.Update(cmd())
	if next != nil {
		app.Update(next())
	}
	if app.coverStats.Files != 0 {
		t.Fatalf("封面统计应刷新为 0，实际 %+v", app.coverStats)
	}
	if len(app.coverImages) != 0 || len(app.coverTried) != 0 {
		t.Fatal("清空封面缓存后应重置内存封面状态")
	}
	if !strings.Contains(app.noticeText, "已清空封面缓存") {
		t.Fatalf("应提示已清空封面缓存，实际 %q", app.noticeText)
	}
}

// runBatchMsgs 递归执行 tea.Batch / tea.Sequence 命令产生的消息并交给 Update 处理。
func runBatchMsgs(t *testing.T, app *App, cmd tea.Cmd) {
	t.Helper()
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		rv := reflect.ValueOf(msg)
		if rv.IsValid() && rv.Kind() == reflect.Slice {
			for i := 0; i < rv.Len(); i++ {
				if sub, ok := rv.Index(i).Interface().(tea.Cmd); ok {
					run(sub)
				}
			}
			return
		}
		if msg != nil {
			app.Update(msg)
		}
	}
	run(cmd)
}

// TestSettingsArrowNavigationAndEnter 校验设置页可以用上下键选中下方项目并回车执行，
// 左右键直接切换播放模式；按住方向键连续触发也能移动。
func TestSettingsArrowNavigationAndEnter(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabSettings
	if app.settingsCursor != settingsItemMode {
		t.Fatalf("默认应选中播放模式，实际 %d", app.settingsCursor)
	}

	// 连续按下键（模拟按住连发）应能从播放模式一路移动到封面缓存项。
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if app.settingsCursor != settingsItemClearAudio {
		t.Fatalf("下键后应选中音频缓存项，实际 %d", app.settingsCursor)
	}
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if app.settingsCursor != settingsItemClearCover {
		t.Fatalf("再次下键应选中封面缓存项，实际 %d", app.settingsCursor)
	}
	app.handleKey(runeKey('k'))
	if app.settingsCursor != settingsItemClearAudio {
		t.Fatalf("k 上移应回到音频缓存项，实际 %d", app.settingsCursor)
	}
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyUp})
	if app.settingsCursor != settingsItemMode {
		t.Fatalf("上键应回到播放模式，实际 %d", app.settingsCursor)
	}

	// 播放模式项：左右键直接选流式 / 缓存优先。
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyRight})
	if app.streaming {
		t.Fatal("右键应切换到缓存优先")
	}
	if app.store.Setting("streaming") != "0" {
		t.Fatalf("应持久化缓存优先设置，实际 %q", app.store.Setting("streaming"))
	}
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyLeft})
	if !app.streaming || app.store.Setting("streaming") != "1" {
		t.Fatalf("左键应切回流式播放，实际 streaming=%v setting=%q", app.streaming, app.store.Setting("streaming"))
	}

	// 音频缓存项：回车执行清空。
	dir := t.TempDir()
	cache, _ := media.NewCache(dir, 5)
	if err := os.WriteFile(filepath.Join(dir, "a.mp3"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.player = media.NewPlayer(catalog.New(), cache, 0.5)
	app.settingsCursor = settingsItemClearAudio
	cmd := app.enterPressed()
	if cmd != nil || !app.settingsConfirm {
		t.Fatal("第一次回车只应进入清空确认态，不应立即清空")
	}
	if stats, _ := cache.Stats(); stats.Files != 1 {
		t.Fatalf("确认前音频缓存不应被删除，实际 %+v", stats)
	}
	cmd = app.enterPressed()
	if cmd == nil {
		t.Fatal("确认后再次回车应返回清空命令")
	}
	runBatchMsgs(t, app, cmd)
	if stats, _ := cache.Stats(); stats.Files != 0 {
		t.Fatalf("回车后音频缓存应清空，实际 %+v", stats)
	}

	// 封面缓存项：回车执行清空。
	app.coverDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(app.coverDir, "b.jpg"), []byte("img"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.settingsCursor = settingsItemClearCover
	cmd = app.enterPressed()
	if cmd != nil || !app.settingsConfirm {
		t.Fatal("第一次回车只应进入清空确认态")
	}
	cmd = app.enterPressed()
	if cmd == nil {
		t.Fatal("确认后再次回车应返回清空命令")
	}
	_, next := app.Update(cmd())
	if next != nil {
		app.Update(next())
	}
	if entries, _ := os.ReadDir(app.coverDir); len(entries) != 0 {
		t.Fatalf("回车后封面缓存应清空，实际 %d 个文件", len(entries))
	}
}

// TestSettingsConfirmCanBeCancelled 校验清空缓存进入确认态后 esc / n / 移动选择都会取消，
// 不会删除任何文件；c / C 只负责定位并进入确认态。
func TestSettingsConfirmCanBeCancelled(t *testing.T) {
	dir := t.TempDir()
	cache, err := media.NewCache(dir, 5)
	if err != nil {
		t.Fatalf("创建缓存失败: %v", err)
	}
	file := filepath.Join(dir, "a.mp3")
	if err := os.WriteFile(file, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := newTestApp(t)
	app.player = media.NewPlayer(catalog.New(), cache, 0.5)
	app.tab = TabSettings
	app.Update(app.loadSettingsStatsCmd()())
	app.settingsCursor = settingsItemClearAudio

	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !app.settingsConfirm {
		t.Fatal("第一次回车应进入确认态")
	}
	if hint := app.statusHint(); !strings.Contains(hint, "确认清空") || !strings.Contains(hint, "esc") {
		t.Fatalf("确认态状态栏应提示确认与取消，实际 %q", hint)
	}
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.settingsConfirm || app.tab != TabSettings {
		t.Fatalf("esc 应只取消确认态、不离开设置页: confirm=%v tab=%d", app.settingsConfirm, app.tab)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("取消后缓存文件应仍在: %v", err)
	}

	// c：定位音频缓存并进入确认态；再按 n 取消。
	app.handleKey(runeKey('c'))
	if app.settingsCursor != settingsItemClearAudio || !app.settingsConfirm {
		t.Fatalf("c 应选中音频缓存并要求确认: cursor=%d confirm=%v", app.settingsCursor, app.settingsConfirm)
	}
	app.handleKey(runeKey('n'))
	if app.settingsConfirm {
		t.Fatal("n 应取消确认")
	}

	// 确认态下移动光标也会取消确认；之后 enter 只是再次进入确认，不是执行。
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	app.handleKey(runeKey('j'))
	if app.settingsConfirm || app.settingsCursor != settingsItemClearCover {
		t.Fatalf("移动光标应取消确认并下移: cursor=%d confirm=%v", app.settingsCursor, app.settingsConfirm)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("取消并移动后缓存文件应仍在: %v", err)
	}
	// C：定位封面缓存并进入确认态，同样不会立即执行。
	app.handleKey(runeKey('C'))
	if app.settingsCursor != settingsItemClearCover || !app.settingsConfirm {
		t.Fatalf("C 应选中封面缓存并要求确认: cursor=%d confirm=%v", app.settingsCursor, app.settingsConfirm)
	}
	// 其它键（如 r 刷新）先取消确认态，不继承确认给下一次回车。
	app.handleKey(runeKey('r'))
	if app.settingsConfirm {
		t.Fatal("刷新应取消确认态")
	}
	if _, cmd := app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil || !app.settingsConfirm {
		t.Fatalf("取消后再次回车只应重新进入确认态: confirm=%v cmdNil=%v", app.settingsConfirm, cmd == nil)
	}
}

// TestSettingsSpaceDoesNotTriggerSettingsActions 校验空格键在设置页仍只控制播放 / 暂停，
// 不会切换播放模式、触发清空或进入确认态。
func TestSettingsSpaceDoesNotTriggerSettingsActions(t *testing.T) {
	app := newTestApp(t)
	fake := &fakePlayer{}
	app.player = fake
	app.tab = TabSettings
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	before := app.streaming

	app.settingsCursor = settingsItemMode
	app.handleKey(space)
	if fake.toggles != 1 || app.streaming != before {
		t.Fatalf("空格应只切换播放/暂停: toggles=%d streaming=%v", fake.toggles, app.streaming)
	}
	app.settingsCursor = settingsItemClearAudio
	app.handleKey(space)
	if fake.toggles != 2 || app.settingsConfirm {
		t.Fatalf("空格不应进入清空确认或执行清空: toggles=%d confirm=%v", fake.toggles, app.settingsConfirm)
	}
	if strings.Contains(app.noticeText, "已清空") {
		t.Fatalf("空格不应触发清空缓存: notice=%q", app.noticeText)
	}
	// 确认态下按空格：取消确认，同时空格仍切换播放。
	app.settingsCursor = settingsItemClearAudio
	app.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !app.settingsConfirm {
		t.Fatal("回车应进入确认态")
	}
	app.handleKey(space)
	if app.settingsConfirm || fake.toggles != 3 {
		t.Fatalf("确认态按空格应取消确认并切换播放: confirm=%v toggles=%d", app.settingsConfirm, fake.toggles)
	}
}
