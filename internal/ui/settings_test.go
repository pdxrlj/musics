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

	_, cmd := app.handleKey(runeKey('C'))
	if cmd == nil {
		t.Fatal("设置页按 C 应返回清封面缓存命令")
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
	if cmd == nil {
		t.Fatal("选中音频缓存项回车应返回清空命令")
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
	if cmd == nil {
		t.Fatal("选中封面缓存项回车应返回清空命令")
	}
	_, next := app.Update(cmd())
	if next != nil {
		app.Update(next())
	}
	if entries, _ := os.ReadDir(app.coverDir); len(entries) != 0 {
		t.Fatalf("回车后封面缓存应清空，实际 %d 个文件", len(entries))
	}
}
