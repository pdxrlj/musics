package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"music_demo/internal/media"
)

// TestVisualStageSize 校验粒子视觉盘输出严格的行列数，每行宽度等于可用列宽。
func TestVisualStageSize(t *testing.T) {
	for _, size := range [][2]int{{110, 12}, {80, 10}, {70, 8}} {
		cols, rows := size[0], size[1]
		out := renderVisualStage(7, cols, rows, true, 210)
		if len(out) != rows {
			t.Fatalf("%dx%d: 行数 %d，期望 %d", cols, rows, len(out), rows)
		}
		for i, row := range out {
			if w := styledWidth(row); w != cols {
				t.Fatalf("%dx%d: 第 %d 行宽 %d，期望 %d", cols, rows, i, w, cols)
			}
		}
	}
}

// TestVisualStageTooSmall 太小就不画，交给上层兜底。
func TestVisualStageTooSmall(t *testing.T) {
	if out := renderVisualStage(3, 6, 12, true, 100); out != nil {
		t.Fatal("列宽不足 8 应返回 nil")
	}
	if out := renderVisualStage(3, 40, 3, true, 100); out != nil {
		t.Fatal("行数不足 4 应返回 nil")
	}
}

// TestVisualStageFreezesWhenPaused 校验暂停时画面是帧号的纯函数定格：
// 不同 frame 传入也应得到完全一致的输出。
func TestVisualStageFreezesWhenPaused(t *testing.T) {
	a := strings.Join(renderVisualStage(0, 90, 10, false, 160), "\n")
	b := strings.Join(renderVisualStage(37, 90, 10, false, 160), "\n")
	if a != b {
		t.Fatal("暂停时两帧输出应完全一致")
	}
}

// TestVisualStageAnimatesWhenPlaying 校验播放时相邻帧确实在变（色相旋转、粒子环绕）。
func TestVisualStageAnimatesWhenPlaying(t *testing.T) {
	a := strings.Join(renderVisualStage(10, 90, 10, true, 160), "\n")
	b := strings.Join(renderVisualStage(11, 90, 10, true, 160), "\n")
	if a == b {
		t.Fatal("播放时相邻帧应有变化")
	}
	if !strings.Contains(a, "▀") {
		t.Fatal("视觉盘应使用半块真彩字符")
	}
}

// TestSpectrumBarWidth 校验频谱行宽正确、暂停时是静止底线、数据变化时画面随之变化。
func TestSpectrumBarWidth(t *testing.T) {
	spec := make([]float64, media.SpectrumBands)
	for i := range spec {
		spec[i] = 0.2 + 0.02*float64(i)
	}
	bar := renderSpectrumBar(spec, 40, true)
	if w := styledWidth(bar); w != 40 {
		t.Fatalf("频谱行宽 %d，期望 40", w)
	}
	if renderSpectrumBar(spec, 40, false) != renderSpectrumBar(nil, 40, false) {
		t.Fatal("暂停时频谱应画静止底线，与数据无关")
	}
	other := make([]float64, len(spec))
	for i := range other {
		other[i] = 0.9
	}
	if renderSpectrumBar(spec, 40, true) == renderSpectrumBar(other, 40, true) {
		t.Fatal("不同频谱数据应画出不同的频谱")
	}
	if got := styledWidth(miniSpectrum(spec, 7, true)); got != 7 {
		t.Fatalf("迷你频谱宽 %d，期望 7", got)
	}
}

// TestBarHitBoundaries 校验进度条命中判定只在行内、起止列闭区间里成立。
func TestBarHitBoundaries(t *testing.T) {
	bar := barHit{row: 8, x0: 20, x1: 60}
	if !bar.hit(20, 8) || !bar.hit(60, 8) || !bar.hit(40, 8) {
		t.Fatal("区间内与端点都应命中")
	}
	if bar.hit(19, 8) || bar.hit(61, 8) {
		t.Fatal("区间外不应命中")
	}
	if bar.hit(40, 7) || bar.hit(40, 9) {
		t.Fatal("其它行不应命中")
	}
	if (barHit{}).hit(0, 0) {
		t.Fatal("未登记（row=0）不该命中，避免误伤默认点击")
	}
}

// TestBarSeekTargetRatio 校验鼠标列按区间比例映射到目标时间，含边界与越界钳制。
func TestBarSeekTargetRatio(t *testing.T) {
	bar := barHit{row: 4, x0: 10, x1: 110} // 100 列区间
	d := 200 * time.Second
	cases := []struct {
		x    int
		want time.Duration
	}{
		{10, 0},
		{110, d},
		{60, 100 * time.Second},
		{5, 0},   // 越界左侧钳到 0
		{500, d}, // 越界右侧钳到总时长
	}
	for _, c := range cases {
		got, ok := barSeekTarget(bar, c.x, d)
		if !ok {
			t.Fatalf("x=%d 应能计算目标", c.x)
		}
		if got != c.want {
			t.Fatalf("x=%d 目标 %v，期望 %v", c.x, got, c.want)
		}
	}
	if _, ok := barSeekTarget(bar, 50, 0); ok {
		t.Fatal("时长未知（<=0）应返回 ok=false")
	}
	if _, ok := barSeekTarget(barHit{row: 1, x0: 5, x1: 5}, 5, d); ok {
		t.Fatal("区间退化（x1<=x0）应返回 ok=false")
	}
}

// TestMouseDragSeeksProgressBar 校验按下进度条行进入拖动、Motion 保持、Release 解除，
// 且点进度条不会触发「点内容区返回」。跳转比例本身由 TestBarSeekTargetRatio 覆盖。
func TestMouseDragSeeksProgressBar(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[0]
	app.now = nowPane{open: true, song: song}
	dur := 260 * time.Second
	app.status = media.Status{
		State: media.StatePlaying, Song: &song,
		Position: 20 * time.Second, Duration: dur, Volume: 0.5,
	}

	// 渲染一次，让 View 登记播放页进度条几何。
	_ = app.View()
	bar := app.nowBar
	if bar.row <= 0 || bar.x1 <= bar.x0 {
		t.Fatalf("播放页进度条几何未登记：%+v", bar)
	}

	mid := (bar.x0 + bar.x1) / 2
	app.handleMouse(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: mid, Y: bar.row})
	if app.drag == nil {
		t.Fatal("按下进度条应进入拖动状态")
	}
	if !app.now.open {
		t.Fatal("点进度条不应触发『点内容区返回』")
	}

	app.handleMouse(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: bar.x1, Y: bar.row})
	if app.drag == nil {
		t.Fatal("拖动过程中应保持拖动状态")
	}

	app.handleMouse(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: bar.x1, Y: bar.row})
	if app.drag != nil {
		t.Fatal("松手应清除拖动状态")
	}
}

// TestClampSeekTarget 校验键盘跳转的目标位置钳制到 [0, duration]。
func TestClampSeekTarget(t *testing.T) {
	s, five, dur := 100*time.Second, 5*time.Second, 200*time.Second
	cases := []struct {
		pos, delta, want time.Duration
	}{
		{s, five, 105 * time.Second},
		{s, -five, 95 * time.Second},
		{2 * time.Second, -five, 0},
		{dur, five, dur},
	}
	for _, c := range cases {
		if got := clampSeek(c.pos, c.delta, dur); got != c.want {
			t.Fatalf("pos=%v delta=%v 得到 %v，期望 %v", c.pos, c.delta, got, c.want)
		}
	}
}

// TestNowKeyArrowSeeksKeepsPageOpen 校验播放页上左右方向键快进/快退，不会误触发返回。
func TestNowKeyArrowSeeksKeepsPageOpen(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[0]
	app.now = nowPane{open: true, song: song}
	app.status = media.Status{State: media.StatePlaying, Song: &song, Position: 20 * time.Second, Duration: 260 * time.Second}

	app.handleKey(tea.KeyMsg{Type: tea.KeyRight})
	if !app.now.open {
		t.Fatal("播放页上按 → 不应关闭页面")
	}
	app.handleKey(tea.KeyMsg{Type: tea.KeyLeft})
	if !app.now.open {
		t.Fatal("播放页上按 ← 不应关闭页面")
	}
}

// TestRankArrowKeysStillSwitchFocus 回归：排行榜页的左右键仍用于切栏，不被进度跳转占用。
func TestRankArrowKeysStillSwitchFocus(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabRank
	app.rank.focus = 0

	app.handleKey(tea.KeyMsg{Type: tea.KeyRight})
	if app.rank.focus != 1 {
		t.Fatalf("排行榜页按 → 应切到右栏，focus=%d", app.rank.focus)
	}
	app.handleKey(tea.KeyMsg{Type: tea.KeyLeft})
	if app.rank.focus != 0 {
		t.Fatalf("排行榜页按 ← 应切到左栏，focus=%d", app.rank.focus)
	}
}

// TestVisualBoxSize 校验带框的粒子视觉严格等于请求尺寸，且是圆角框。
func TestVisualBoxSize(t *testing.T) {
	box := visualBox(5, 30, 14, true, 200)
	if len(box) != 14 {
		t.Fatalf("框高 %d，期望 14", len(box))
	}
	if !strings.HasPrefix(box[0], "╭") || !strings.HasSuffix(box[len(box)-1], "╯") {
		t.Fatal("上下应是圆角边框")
	}
	for i, row := range box {
		if w := styledWidth(row); w != 30 {
			t.Fatalf("第 %d 行宽 %d，期望 30", i, w)
		}
	}
	if visualBox(5, 9, 5, true, 200) != nil {
		t.Fatal("内部空间太小时应返回 nil 供兜底")
	}
}

// TestDetailArtIsFrozenParticleBox 校验详情页左侧换成粒子圆盘：未播放时定格，播放时逐帧变化。
func TestDetailArtIsFrozenParticleBox(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[0]

	app.anim = 0
	idleA := strings.Join(app.detailArt(song, 30, 14), "\n")
	app.anim = 9
	idleB := strings.Join(app.detailArt(song, 30, 14), "\n")
	if idleA != idleB {
		t.Fatal("未播放时详情页视觉应定格")
	}
	if !strings.Contains(idleA, "▀") {
		t.Fatal("应画粒子圆盘而非像素化封面")
	}

	app.status = media.Status{State: media.StatePlaying, Song: &song, Duration: 260 * time.Second}
	app.anim = 0
	playA := strings.Join(app.detailArt(song, 30, 14), "\n")
	app.anim = 9
	playB := strings.Join(app.detailArt(song, 30, 14), "\n")
	if playA == playB {
		t.Fatal("播放中详情页视觉应逐帧变化")
	}
}
