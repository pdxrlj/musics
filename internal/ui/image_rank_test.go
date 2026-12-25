package ui

import (
	"bytes"
	"image"
	"image/color"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/guohuiyuan/music-lib/model"

	"music_demo/internal/media"
)

// gradientImage 生成一张彩色渐变测试图（非纯色，便于验证象限块分割）。
func gradientImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(x * 255 / maxInt(w-1, 1)),
				G: uint8(y * 255 / maxInt(h-1, 1)),
				B: uint8((x + y) * 255 / maxInt(w+h, 1)),
				A: 255,
			})
		}
	}
	return img
}

// TestParseImageMode 校验命令行 / 环境变量的协议取值解析。
func TestParseImageMode(t *testing.T) {
	cases := map[string]imageProtocol{
		"kitty":    imgKitty,
		"KITTY":    imgKitty,
		"iterm":    imgIterm,
		"iterm2":   imgIterm,
		"inline":   imgIterm,
		"sixel":    imgSixel,
		"quadrant": imgQuadrant,
		"blocks":   imgQuadrant,
		"off":      imgOff,
		"none":     imgOff,
	}
	for mode, want := range cases {
		if got := parseImageMode(mode); got != want {
			t.Fatalf("parseImageMode(%q)=%v，期望 %v", mode, got, want)
		}
	}
	if parseImageMode("auto") == imgOff {
		t.Fatal("auto 应走自动探测，不应直接关闭")
	}
	if (imgKitty).String() != "kitty" || (imgIterm).String() != "iterm2" || (imgSixel).String() != "sixel" || (imgOff).String() != "off" || (imgQuadrant).String() != "quadrant" {
		t.Fatal("协议名称不符合预期")
	}
	if !strings.Contains((imgSixel).label(), "Sixel") {
		t.Fatalf("Sixel 的帮助面板名称应包含 Sixel，实际 %q", (imgSixel).label())
	}
}

// TestDetectImageProtocolWezTerm 校验 WezTerm 走 iTerm2（Windows 下由 ConPTY 专用
// 输出通道发图），iTerm2 同样走内联图，Ghostty 走 Kitty。
func TestDetectImageProtocolWezTerm(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("WT_SESSION", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("TERM_PROGRAM", "WezTerm")
	t.Setenv("WEZTERM_EXECUTABLE", `D:\software\WezTerm\wezterm-gui.exe`)
	if got := detectImageProtocol(); got != imgIterm {
		t.Fatalf("WezTerm 应判定为 iTerm2 内联图协议，实际 %v", got)
	}

	t.Setenv("TERM_PROGRAM", "iTerm.app")
	t.Setenv("WEZTERM_EXECUTABLE", "")
	if got := detectImageProtocol(); got != imgIterm {
		t.Fatalf("iTerm2 应判定为 iTerm2 内联图协议，实际 %v", got)
	}

	t.Setenv("TERM_PROGRAM", "ghostty")
	if got := detectImageProtocol(); got != imgKitty {
		t.Fatalf("Ghostty 应判定为 Kitty 协议，实际 %v", got)
	}

	t.Setenv("TERM_PROGRAM", "Apple_Terminal")
	if got := detectImageProtocol(); got != imgQuadrant {
		t.Fatalf("不支持的终端应退回象限块，实际 %v", got)
	}
}

// TestDetectImageProtocolWindowsTerminal 校验 Windows Terminal 走 Sixel：
// 它只设置 WT_SESSION、不设置 TERM_PROGRAM；tmux/screen 里仍退回象限块。
func TestDetectImageProtocolWindowsTerminal(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("KITTY_WINDOW_ID", "")
	t.Setenv("GHOSTTY_RESOURCES_DIR", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("WEZTERM_EXECUTABLE", "")
	t.Setenv("WT_SESSION", "{8e6c2d4b-5f1a-4c3e-9d7b-2a1f0e9c8b7a}")
	if got := detectImageProtocol(); got != imgSixel {
		t.Fatalf("Windows Terminal 应判定为 Sixel，实际 %v", got)
	}

	// tmux 没有 passthrough，图形序列会被吞掉，仍应退回象限块。
	t.Setenv("TMUX", "/tmp/tmux-1000/default,123,0")
	if got := detectImageProtocol(); got != imgQuadrant {
		t.Fatalf("tmux 里应退回象限块，实际 %v", got)
	}
}

// TestConptyItermOverlay 校验 Windows WezTerm 的 iTerm2 覆盖通道：
// 不走 View.Images，而是由 OutputWriter 在帧尾追加带光标显示/隐藏的发图序列。
func TestConptyItermOverlay(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("ConPTY 发图通道仅 Windows 需要")
	}
	t.Setenv("TMUX", "")
	app := newTestApp(t)
	t.Setenv("TERM_PROGRAM", "WezTerm")
	t.Setenv("WEZTERM_EXECUTABLE", `D:\software\WezTerm\wezterm-gui.exe`)
	app.imgProto = imgIterm
	app.coverImages["k"] = gradientImage(120, 120)

	// 覆盖通道不启用 View.Images，也不给 Bubble Tea 传协议选项。
	if v := app.View(); len(v.Images) != 0 {
		t.Fatalf("ConPTY 模式不应使用 View.Images，实际 %d 张", len(v.Images))
	}
	if opts := app.ImageOptions(); opts != nil {
		t.Fatalf("ConPTY 模式不应传 Bubble Tea 图像协议选项，实际 %d 个", len(opts))
	}

	frame := "line0\n" + "╭" + artSentinel(0) + "──╮" + "\nline2"
	app.artReqs = []artRequest{{key: "k", cols: 6, rows: 2}}
	out := app.applyArtOverlay(frame)
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("哨兵应被清除")
	}
	if out != "line0\n╭──╮\nline2" {
		t.Fatalf("帧文本不应再夹带控制序列: %q", out)
	}

	app.overlayMu.Lock()
	seq := app.overlaySeq
	app.overlayMu.Unlock()
	for _, want := range []string{
		"\x1b[?25h", // 发图前显示光标
		"\x1b[2;2H", // 绝对定位到占位块左上角
		"1337;File=inline=1;width=6;height=2;preserveAspectRatio=0;doNotMoveCursor=1:",
		"\x1b[?25l", // 发完隐藏光标
	} {
		if !strings.Contains(seq, want) {
			t.Fatalf("发图序列缺少 %q: %q", want, seq)
		}
	}
	if strings.Index(seq, "\x1b[?25h") > strings.Index(seq, "1337;File") {
		t.Fatalf("显示光标必须在发图之前: %q", seq)
	}

	var buf bytes.Buffer
	w := app.OutputWriter(&buf)
	if _, err := w.Write([]byte("frame-body")); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !strings.HasPrefix(got, "frame-body") || !strings.Contains(got, seq) {
		t.Fatalf("OutputWriter 应在帧文本后追加发图序列: %q", got)
	}

	// 退出 alt screen 的清理写入不能再补画封面。
	buf.Reset()
	if _, err := w.Write([]byte("teardown\x1b[?1049l")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "1337;File") {
		t.Fatalf("退出 alt screen 时不应再发图: %q", buf.String())
	}

	// 非 WezTerm 环境 OutputWriter 直接透传。
	nonWez := newTestApp(t)
	nonWez.imgProto = imgIterm
	if nonWez.OutputWriter(&buf) != &buf {
		t.Fatal("非 ConPTY 模式应直接返回原 writer")
	}
}

// TestRenderQuadrantSizeAndColor 校验象限块渲染的行列数、真彩序列与纯色退化。
func TestRenderQuadrantSizeAndColor(t *testing.T) {
	rows := renderQuadrant(gradientImage(64, 64), 10, 6)
	if len(rows) != 6 {
		t.Fatalf("应有 6 行，实际 %d", len(rows))
	}
	for i, row := range rows {
		if w := styledWidth(row); w != 10 {
			t.Fatalf("第 %d 行宽 %d，期望 10", i, w)
		}
		if !strings.Contains(row, "\x1b[") {
			t.Fatalf("第 %d 行缺少真彩序列", i)
		}
	}
	joined := strings.Join(rows, "\n")
	if !strings.ContainsAny(joined, "▘▝▖▗▀▄▌▐▚▞▙▛▜▟") {
		t.Fatal("渐变图应出现象限块字符")
	}
	if !strings.Contains(joined, "38;2;") || !strings.Contains(joined, "48;2;") {
		t.Fatal("应同时输出前景与背景真彩色")
	}

	// 纯色图：整格同色，用空格 + 背景色表示。
	solid := renderQuadrant(solidImage(32, 32, color.RGBA{R: 10, G: 20, B: 30, A: 255}), 6, 3)
	solidText := strings.Join(solid, "\n")
	if strings.ContainsAny(solidText, "▀▄▌▐") {
		t.Fatal("纯色图不该出现半块/象限字符")
	}
	if !strings.Contains(solidText, "48;2;10;20;30") {
		t.Fatalf("纯色图的背景色没有传递到终端序列: %q", solidText)
	}
	if renderQuadrant(nil, 4, 2) != nil {
		t.Fatal("空图应返回 nil")
	}
}

// TestThumbExactSize 校验缩略图无论有没有真实封面都严格等于请求尺寸。
func TestThumbExactSize(t *testing.T) {
	app := newTestApp(t)
	for _, size := range [][2]int{{6, 3}, {7, 3}, {9, 3}, {12, 4}, {20, 8}} {
		lines := app.thumb("missing", "kugou", size[0], size[1])
		if len(lines) != size[1] {
			t.Fatalf("%v 缩略图应有 %d 行，实际 %d", size, size[1], len(lines))
		}
		for i, line := range lines {
			if w := styledWidth(line); w != size[0] {
				t.Fatalf("%v 第 %d 行宽 %d，期望 %d", size, i, w, size[0])
			}
		}
	}

	app.coverImages["k"] = gradientImage(80, 80)
	lines := app.thumb("k", "kugou", 9, 3)
	if len(lines) != 3 {
		t.Fatalf("有图缩略图应有 3 行，实际 %d", len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w != 9 {
			t.Fatalf("有图缩略图第 %d 行宽 %d，期望 9", i, w)
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), "\x1b[") {
		t.Fatal("有图缩略图应使用真彩渲染")
	}
	again := app.thumb("k", "kugou", 9, 3)
	if strings.Join(again, "\n") != strings.Join(lines, "\n") {
		t.Fatal("相同尺寸的缩略图应命中缓存")
	}

	// 关闭封面后一律退回字符 / 迷你封面。
	app.coverOff = true
	if got := app.thumb("k", "kugou", 9, 3); strings.Join(got, "\n") != strings.Join(cover("kugou", 9, 3), "\n") {
		t.Fatal("关闭封面后应退回按来源生成的字符封面")
	}
}

// TestArtBlockQuadrantFrame 校验象限块封面块的外框尺寸与无图兜底。
func TestArtBlockQuadrantFrame(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgQuadrant
	app.coverImages["k"] = gradientImage(120, 120)

	art := app.artBlock("k", "kugou", 24, 8)
	if len(art) != 8 {
		t.Fatalf("封面块应有 8 行，实际 %d", len(art))
	}
	for i, line := range art {
		if w := styledWidth(line); w != 24 {
			t.Fatalf("第 %d 行宽 %d，期望 24", i, w)
		}
	}
	if !strings.Contains(art[0], "╭") || !strings.Contains(art[0], "\x1b[") {
		t.Fatalf("顶边应是带封面渐变色的圆角边框: %q", art[0])
	}
	if !strings.Contains(art[len(art)-1], "╯") {
		t.Fatal("底边应是圆角边框")
	}

	fb := app.artBlock("none", "kugou", 24, 8)
	if len(fb) != 8 {
		t.Fatalf("无图兜底应有 8 行，实际 %d", len(fb))
	}
	if !strings.Contains(strings.Join(fb, ""), "KUGOU") {
		t.Fatal("无图时应退回按来源生成的字符封面")
	}
}

// TestApplyArtOverlayBuildsKittyImage 校验 Kitty/iTerm2 协议下占位哨兵会转换成 View.Images。
func TestApplyArtOverlayBuildsKittyImage(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgKitty
	img := gradientImage(120, 120)
	app.coverImages["k"] = img
	frame := "line0\n" + "╭" + artSentinel(0) + "──╮" + "\nline2"

	app.artReqs = []artRequest{{key: "k", cols: 6, rows: 2}}
	out := app.applyArtOverlay(frame)
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("哨兵应被清除")
	}
	if out != "line0\n╭──╮\nline2" {
		t.Fatalf("占位符应被去掉且不附加任何终端控制序列: %q", out)
	}
	if len(app.frameImages) != 1 {
		t.Fatalf("应生成 1 张 View.Image，实际 %d 张", len(app.frameImages))
	}
	got := app.frameImages[0]
	if got.Key != "k" || got.Image != img || got.X != 1 || got.Y != 1 || got.Width != 6 || got.Height != 2 {
		t.Fatalf("图像位置/尺寸/键不正确: %+v", got)
	}
	if got.Fit != tea.FitCover {
		t.Fatalf("图像应按封面方式填满框，实际 Fit=%v", got.Fit)
	}

	// 下一帧没有封面请求时应清掉上一帧的图像。
	app.artReqs = nil
	if out := app.applyArtOverlay("plain frame"); out != "plain frame" {
		t.Fatalf("纯文本帧不应改变内容: %q", out)
	}
	if len(app.frameImages) != 0 {
		t.Fatalf("没有封面请求时应清空 frameImages，实际 %d 张", len(app.frameImages))
	}

	// 图片尚未加载好时只保留边框，不生成图像。
	app.artReqs = []artRequest{{key: "missing", cols: 4, rows: 2}}
	_ = app.applyArtOverlay("a" + artSentinel(0) + "b")
	if len(app.frameImages) != 0 {
		t.Fatal("缺图时不应生成 Image")
	}
}

// TestApplyArtOverlayMultipleImages 校验一帧多张封面各自带独立坐标与尺寸。
func TestApplyArtOverlayMultipleImages(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgIterm
	imgA := gradientImage(80, 80)
	imgB := gradientImage(90, 90)
	app.coverImages["a"] = imgA
	app.coverImages["b"] = imgB
	frame := "top\n" + artSentinel(0) + "    \nmid\n" + artSentinel(1) + "    "

	app.artReqs = []artRequest{{key: "a", cols: 4, rows: 2}, {key: "b", cols: 5, rows: 3}}
	out := app.applyArtOverlay(frame)
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("最终文本不应残留哨兵")
	}
	if len(app.frameImages) != 2 {
		t.Fatalf("应生成 2 张图像，实际 %d 张", len(app.frameImages))
	}
	if app.frameImages[0].Key != "a" || app.frameImages[0].X != 0 || app.frameImages[0].Y != 1 || app.frameImages[0].Width != 4 || app.frameImages[0].Height != 2 {
		t.Fatalf("第一张图像坐标/尺寸不正确: %+v", app.frameImages[0])
	}
	if app.frameImages[1].Key != "b" || app.frameImages[1].X != 0 || app.frameImages[1].Y != 3 || app.frameImages[1].Width != 5 || app.frameImages[1].Height != 3 {
		t.Fatalf("第二张图像坐标/尺寸不正确: %+v", app.frameImages[1])
	}
}

// TestThumbOverlayUsesPlaceholder 校验覆盖式协议下缩略图输出空白占位，并由 View.Images 绘制。
func TestThumbOverlayUsesPlaceholder(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgKitty
	app.coverImages["k"] = gradientImage(80, 80)

	lines := app.thumb("k", "kugou", 8, 4)
	if len(lines) != 4 {
		t.Fatalf("缩略图应有 4 行，实际 %d", len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w != 8 {
			t.Fatalf("第 %d 行宽 %d，期望 8（哨兵应为零宽）", i, w)
		}
	}
	if len(app.artReqs) != 1 || app.artReqs[0].key != "k" || app.artReqs[0].cols != 8 || app.artReqs[0].rows != 4 {
		t.Fatalf("应登记一次 8x4 的缩略图请求: %+v", app.artReqs)
	}
	out := app.applyArtOverlay(strings.Join(lines, "\n"))
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("最终输出不应残留哨兵控制字符")
	}
	if len(app.frameImages) != 1 {
		t.Fatalf("应生成 1 张缩略图 Image，实际 %d 张", len(app.frameImages))
	}
	got := app.frameImages[0]
	if got.Key != "k" || got.X != 0 || got.Y != 0 || got.Width != 8 || got.Height != 4 {
		t.Fatalf("缩略图坐标/尺寸不正确: %+v", got)
	}
}

// TestDiscoverThumbsUseImages 校验推荐页的歌单缩略图都登记到 View.Images。
func TestDiscoverThumbsUseImages(t *testing.T) {
	app := newTestApp(t)
	app.width, app.height = 120, 34
	app.tab = TabDiscover
	app.imgProto = imgKitty
	shotDiscover(app, shotSongs())

	out := app.viewContent()
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("最终帧不应残留哨兵")
	}
	if len(app.frameImages) < 3 {
		t.Fatalf("推荐页多张歌单缩略图应全部登记为 Image，实际 %d 张", len(app.frameImages))
	}
	for i, img := range app.frameImages {
		if img.Image == nil || img.Width < 1 || img.Height < 1 || img.Key == "" {
			t.Fatalf("第 %d 张图像请求不完整: %+v", i, img)
		}
	}
}

// TestViewCarriesImages 校验 View() 会把本帧封面挂到 Bubble Tea v2 的 View.Images。
func TestViewCarriesImages(t *testing.T) {
	app := newTestApp(t)
	songs := shotSongs()
	app.tab = TabSearch
	app.imgProto = imgIterm
	app.coverImages[songs[0].Key()] = shotCoverArt(160, 160, 1)
	app.search.list.Set(songs)

	v := app.View()
	if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion {
		t.Fatal("View 应保留全屏与鼠标声明")
	}
	if len(v.Images) != 1 {
		t.Fatalf("搜索页预览封面应出现在 View.Images，实际 %d 张", len(v.Images))
	}
	if v.Images[0].Key != songs[0].Key() || v.Images[0].Image == nil {
		t.Fatalf("View.Image 内容不正确: %+v", v.Images[0])
	}
	if strings.ContainsAny(v.Content, "\x0e\x0f") {
		t.Fatal("View.Content 不应包含封面占位哨兵")
	}

	// 切到象限块协议后不再使用 View.Images。
	app.imgProto = imgQuadrant
	v = app.View()
	if len(v.Images) != 0 {
		t.Fatalf("象限块协议不应使用 View.Images，实际 %d 张", len(v.Images))
	}
}

// TestApplyArtOverlayQuadrantStripsSentinel 校验非覆盖协议下哨兵只被抹掉，不产生图像。
func TestApplyArtOverlayQuadrantStripsSentinel(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgQuadrant
	out := app.applyArtOverlay("a" + artSentinel(0) + "b")
	if out != "ab" {
		t.Fatalf("象限块模式应直接去掉哨兵，实际 %q", out)
	}
	if len(app.frameImages) != 0 {
		t.Fatal("象限块模式不应生成 View.Images")
	}
}

// TestImageOptions 校验命令行指定的图像协议会转换成 Bubble Tea v2 选项。
func TestImageOptions(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgQuadrant
	if opts := app.ImageOptions(); opts != nil {
		t.Fatalf("象限块模式不应给 Bubble Tea 传协议选项，实际 %d 个", len(opts))
	}
	app.imgProto = imgKitty
	if opts := app.ImageOptions(); len(opts) != 1 {
		t.Fatalf("Kitty 模式应传 1 个协议选项，实际 %d", len(opts))
	}
	app.imgProto = imgIterm
	if opts := app.ImageOptions(); len(opts) != 1 {
		t.Fatalf("iTerm2 模式应传 1 个协议选项，实际 %d", len(opts))
	}
	app.imgProto = imgSixel
	if opts := app.ImageOptions(); len(opts) != 1 {
		t.Fatalf("Sixel 模式应传 1 个协议选项，实际 %d", len(opts))
	}
	app.coverOff = true
	if opts := app.ImageOptions(); opts != nil {
		t.Fatalf("关闭封面后不应再传协议选项，实际 %d 个", len(opts))
	}
}

// TestSixelUsesViewImages 校验 Sixel 与 Kitty / iTerm2 一样走 View.Images：
// 封面块只留边框和零宽哨兵，整帧后按坐标转换成 tea.Image。
func TestSixelUsesViewImages(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgSixel
	if !app.overlayArt() {
		t.Fatal("Sixel 应使用覆盖式 View.Images 渲染")
	}
	img := gradientImage(120, 120)
	app.coverImages["k"] = img

	art := app.artBlock("k", "kugou", 24, 8)
	if len(art) != 8 {
		t.Fatalf("Sixel 封面块应有 8 行，实际 %d", len(art))
	}
	out := app.applyArtOverlay(strings.Join(art, "\n"))
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("Sixel 帧不应残留哨兵")
	}
	if len(app.frameImages) != 1 {
		t.Fatalf("Sixel 应生成 1 张 View.Image，实际 %d 张", len(app.frameImages))
	}
	got := app.frameImages[0]
	if got.Key != "k" || got.Image != img || got.X != 1 || got.Y != 1 || got.Width != 22 || got.Height != 6 {
		t.Fatalf("Sixel 图像位置/尺寸/键不正确: %+v", got)
	}
	if got.Fit != tea.FitCover {
		t.Fatalf("Sixel 图像应按封面方式填满框，实际 Fit=%v", got.Fit)
	}
	// 真实 View() 里同样会携带 Sixel 图像：用搜索页的预览封面验证整条链路。
	songs := shotSongs()
	app.tab = TabSearch
	app.coverImages[songs[0].Key()] = shotCoverArt(160, 160, 1)
	app.search.list.Set(songs)
	if v := app.View(); len(v.Images) != 1 {
		t.Fatalf("View() 应把 Sixel 图像挂到 View.Images，实际 %d 张", len(v.Images))
	}

	// Sixel 不走 WezTerm 的 iTerm2 专用输出通道，OutputWriter 保持透传。
	var buf bytes.Buffer
	if app.OutputWriter(&buf) != &buf {
		t.Fatal("Sixel 模式 OutputWriter 应直接返回原 writer")
	}
}

// TestBuildRankRowsGroups 校验榜单按分组展开、分组顺序按首次出现、未分组归入「榜单」。
func TestBuildRankRowsGroups(t *testing.T) {
	lists := []model.TopList{
		{ID: "1", Name: "热歌", Extra: map[string]string{"group": "主题榜"}},
		{ID: "2", Name: "TOP500", Extra: map[string]string{"group": "特色榜"}},
		{ID: "3", Name: "飙升", Extra: map[string]string{"group": "特色榜"}},
		{ID: "4", Name: "新歌", Extra: map[string]string{"group": "主题榜"}},
		{ID: "5", Name: "无分组"},
	}
	rows := buildRankRows(lists)
	got := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.header != "" {
			got = append(got, "["+r.header+"]")
			continue
		}
		got = append(got, lists[r.idx].Name)
	}
	want := []string{"[主题榜]", "热歌", "新歌", "[特色榜]", "TOP500", "飙升", "[榜单]", "无分组"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("分组展开错误:\n got=%v\nwant=%v", got, want)
	}
}

// TestGroupRankEntriesMatchesDisplayOrder 校验榜单按分组重排后，切片下标顺序与左栏展示顺序一致。
// 酷狗接口返回的榜单在分组之间是交错的（热门榜、曲风榜混排），若按原始下标 ±1 移动，
// 高亮会在屏幕上跨分组乱跳。
func TestGroupRankEntriesMatchesDisplayOrder(t *testing.T) {
	lists := []model.TopList{
		{ID: "hot", Name: "热门单曲", Extra: map[string]string{"group": "热门"}},
		{ID: "top500", Name: "TOP500", Extra: map[string]string{"group": "热门榜"}},
		{ID: "mainland", Name: "内地榜", Extra: map[string]string{"group": "热门榜"}},
		{ID: "guochao", Name: "国潮音乐榜", Extra: map[string]string{"group": "曲风榜"}},
		{ID: "shipinhao", Name: "视频号热歌榜", Extra: map[string]string{"group": "热门榜"}},
		{ID: "minyao", Name: "民谣榜", Extra: map[string]string{"group": "曲风榜"}},
		{ID: "wangluo", Name: "网络热歌榜", Extra: map[string]string{"group": "热门榜"}},
	}
	got := groupRankEntries(lists)
	want := []string{"热门单曲", "TOP500", "内地榜", "视频号热歌榜", "网络热歌榜", "国潮音乐榜", "民谣榜"}
	if len(got) != len(want) {
		t.Fatalf("重排后条数应为 %d，实际 %d", len(want), len(got))
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("第 %d 项应为 %s，实际 %s", i, name, got[i].Name)
		}
	}
	// 左栏展示顺序（去掉分组标题行）应与重排后的切片下标一一对应。
	rows := buildRankRows(got)
	next := 0
	for _, r := range rows {
		if r.header != "" {
			continue
		}
		if r.idx != next {
			t.Fatalf("展示行下标应连续递增：期望 %d，实际 %d（%s）", next, r.idx, got[r.idx].Name)
		}
		next++
	}
	// 逐项移动：从“国潮音乐榜”按 j 应到“民谣榜”，而不是跳到别的分组。
	app := newTestApp(t)
	app.tab = TabRank
	app.rank.focus = 0
	app.rank.lists = got
	app.rank.listSel = 5
	app.moveCursor(1)
	if app.rank.listSel != 6 || app.rank.lists[app.rank.listSel].Name != "民谣榜" {
		t.Fatalf("从国潮音乐榜下移应到民谣榜，实际选中 %d(%s)", app.rank.listSel, app.rank.lists[app.rank.listSel].Name)
	}
	app.rank.listSel = 3
	app.moveCursor(1)
	if app.rank.listSel != 4 || app.rank.lists[app.rank.listSel].Name != "网络热歌榜" {
		t.Fatalf("从视频号热歌榜下移应到网络热歌榜，实际选中 %d(%s)", app.rank.listSel, app.rank.lists[app.rank.listSel].Name)
	}
}

// TestWindowForRowKeepsSelectionVisible 校验按显示行滚动的窗口计算。
func TestWindowForRowKeepsSelectionVisible(t *testing.T) {
	off := 0
	if s, e := windowForRow(0, &off, 20, 5); s != 0 || e != 5 {
		t.Fatalf("首行窗口应为 0-5，实际 %d-%d", s, e)
	}
	if s, e := windowForRow(7, &off, 20, 5); off != 3 || s != 3 || e != 8 {
		t.Fatalf("下移后窗口应为 3-8，实际 %d-%d off=%d", s, e, off)
	}
	if s, e := windowForRow(2, &off, 20, 5); off != 2 || s != 2 || e != 7 {
		t.Fatalf("上移后窗口应为 2-7，实际 %d-%d off=%d", s, e, off)
	}
	off = 99
	if s, e := windowForRow(19, &off, 20, 5); off != 15 || s != 15 || e != 20 {
		t.Fatalf("末行窗口应为 15-20，实际 %d-%d off=%d", s, e, off)
	}
	if s, e := windowForRow(3, &off, 0, 5); s != 0 || e != 0 {
		t.Fatalf("空列表窗口应为 0-0，实际 %d-%d", s, e)
	}
}

// TestRankPageShowsGroupedChartsAndHeader 校验排行页的分组目录与右栏榜单信息头。
func TestRankPageShowsGroupedChartsAndHeader(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.tab = TabRank
	app.rank.focus = 1
	app.rank.lists = []model.TopList{
		{ID: hotListID, Name: "热门单曲", Source: "kugou", Extra: map[string]string{"group": "热门"}},
		{ID: "8888", Name: "酷狗TOP500", Source: "kugou", TrackCount: 500, UpdateFrequency: "每天更新",
			Description: "全站播放量最高的 500 首歌曲，每天更新。", Extra: map[string]string{"group": "特色榜"}},
	}
	app.rank.listSel = 1
	app.rank.listName = "酷狗TOP500"
	app.rank.songs.Set(songs)

	out := app.viewContent()
	for _, want := range []string{"热门", "特色榜", "酷狗TOP500", "500 首", "每天更新", "全站播放量最高"} {
		if !strings.Contains(out, want) {
			t.Fatalf("排行页缺少 %q", want)
		}
	}
	if len(app.rankGeom.listRowIdx) == 0 {
		t.Fatal("应登记榜单目录的鼠标命中行")
	}
	if app.rankGeom.listRowIdx[0] != -1 {
		t.Fatalf("第一行应是分组标题（-1），实际 %d", app.rankGeom.listRowIdx[0])
	}
	// 点分组标题不切换榜单，点条目切换。
	app.handleMouse(clickAt(app.rankGeom.listX0+2, app.rankGeom.listY0))
	if app.rank.listSel != 1 {
		t.Fatalf("点分组标题不应改变选中榜单，实际 %d", app.rank.listSel)
	}
	app.handleMouse(clickAt(app.rankGeom.listX0+2, app.rankGeom.listY0+1))
	if app.rank.listSel != 0 {
		t.Fatalf("点第 1 个榜单应选中它，实际 %d", app.rank.listSel)
	}
}

// TestPlaylistCardRendersThumb 校验推荐页歌单卡片的尺寸与缩略图。
func TestPlaylistCardRendersThumb(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgQuadrant
	pl := model.Playlist{ID: "1", Name: "热歌榜", TrackCount: 50, Creator: "汽水音乐", Description: "抖音热门 BGM", Source: "soda"}
	app.coverImages[playlistCoverKey(pl)] = gradientImage(80, 80)

	card := app.renderPlaylistCard(pl, 30, true, true)
	if len(card) != discoverCardH {
		t.Fatalf("歌单卡片应有 %d 行，实际 %d", discoverCardH, len(card))
	}
	for i, line := range card {
		if w := styledWidth(line); w != 30 {
			t.Fatalf("第 %d 行宽 %d，期望 30", i, w)
		}
	}
	joined := strings.Join(card, "\n")
	plain := ansi.Strip(joined)
	if !strings.HasPrefix(plain, "╭") || !strings.Contains(plain, "╰") || !strings.Contains(plain, "│") {
		t.Fatalf("歌单卡片应是四周带圆角实线边框的胶囊样式: %q", plain)
	}
	if !strings.Contains(joined, "\x1b[") {
		t.Fatal("有封面图时卡片应包含缩略图真彩序列")
	}
	if !strings.Contains(joined, "热歌榜") || !strings.Contains(joined, "50 首") {
		t.Fatalf("卡片应展示歌单名与曲目数: %q", joined)
	}
}

// TestWrapTextAvoidsLeadingPunctuation 校验折行不会把标点放到行首。
func TestWrapTextAvoidsLeadingPunctuation(t *testing.T) {
	lines := wrapText("每天更新，汇聚全站播放量最高的歌曲。", 8, 4)
	if len(lines) < 2 {
		t.Fatalf("应折成多行，实际 %v", lines)
	}
	for i, line := range lines {
		if line == "" {
			t.Fatalf("第 %d 行为空", i)
		}
		r := []rune(line)[0]
		if noLineStart(r) {
			t.Fatalf("第 %d 行以标点开头: %q", i, line)
		}
		if w := styledWidth(line); w > 8 {
			t.Fatalf("第 %d 行宽 %d 超过 8: %q", i, w, line)
		}
	}
	// 超出行数时末行带省略号。
	clipped := wrapText("一二三四五六七八九十一二三四五六七八九十", 6, 2)
	if len(clipped) != 2 || !strings.HasSuffix(clipped[1], "…") {
		t.Fatalf("超出行数应截断并加省略号: %v", clipped)
	}
}

// TestRankChartHeaderShape 校验榜单信息头严格等于请求行列数，且包含封面、胶囊、简介与贴底的 TOP3。
func TestRankChartHeaderShape(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	app.rank.songs.Set(songs)
	entry := model.TopList{
		ID: "8888", Name: "酷狗TOP500", Source: "kugou", TrackCount: 500,
		UpdateFrequency: "每天更新", PlayCount: 123456789,
		Description: "全站播放量最高的 500 首歌曲，每天更新。",
		Extra:       map[string]string{"group": "特色榜"},
	}
	src, _ := app.cat.Source("kugou")
	header := app.rankChartHeader(entry, src, 70, 10)
	if len(header) != 10 {
		t.Fatalf("信息头应有 10 行，实际 %d", len(header))
	}
	for i, line := range header {
		if w := styledWidth(line); w != 70 {
			t.Fatalf("第 %d 行宽 %d，期望 70", i, w)
		}
	}
	text := strings.Join(header, "\n")
	for _, want := range []string{"酷狗TOP500", "每天更新", "500 首", "1.2 亿", "全站播放量最高", "TOP 3", "晴天"} {
		if !strings.Contains(text, want) {
			t.Fatalf("信息头缺少 %q", want)
		}
	}
	// TOP3 贴底：最后一行应是第三名。
	if !strings.Contains(header[len(header)-1], "夜曲") {
		t.Fatalf("最后一行应为第三名预览，实际 %q", header[len(header)-1])
	}
	// 高度不足时不显示信息头。
	if got := app.rankChartHeader(entry, src, 70, 5); got != nil {
		t.Fatalf("行数不足应返回 nil，实际 %d 行", len(got))
	}
}

// TestRankHeaderHeightCompact 校验榜单信息头高度封顶 10 行，高终端下不再占用过多空间。
func TestRankHeaderHeightCompact(t *testing.T) {
	cases := []struct {
		bodyH int
		want  int
	}{
		{60, 10}, // 高终端：封顶 10 行
		{40, 10},
		{14, 10},
		{12, 8}, // 空间紧张时降到 8 行
		{10, 0}, // 放不下就不显示
	}
	for _, c := range cases {
		if got := rankHeaderHeight(c.bodyH); got != c.want {
			t.Fatalf("bodyH=%d 时信息头高度应为 %d，实际 %d", c.bodyH, c.want, got)
		}
	}
}

// coverBandRows 取出整帧里封面覆盖的行，用于断言播放中这些行保持逐字节不变。
func coverBandRows(frame string, firstRow, rows int) []string {
	lines := strings.Split(frame, "\n")
	if firstRow < 0 || rows <= 0 || firstRow+rows > len(lines) {
		return nil
	}
	return append([]string(nil), lines[firstRow:firstRow+rows]...)
}

// TestDetailPlaybackKeepsCoverRowsStatic 校验详情页播放时每帧变化的跳动指示与进度条
// 不会落在封面覆盖行里：WezTerm 等把图像绑在单元格上的终端在整行重写时会擦掉图像，
// 封面行每帧都变就会不停重发整张封面，画面持续闪烁并出现横向黑带。
func TestDetailPlaybackKeepsCoverRowsStatic(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]
	// 宽 80 不显示侧栏，避免侧栏「正在播放」缩略图干扰断言。
	app.width, app.height = 80, 30
	app.imgProto = imgIterm
	app.coverImages[song.Key()] = gradientImage(120, 120)
	fake := &fakePlayer{status: media.Status{
		State: media.StatePlaying, Song: &song,
		Position: 10 * time.Second, Duration: 200 * time.Second, Volume: 0.7,
	}}
	app.player = fake
	app.detail = detailPane{open: true, song: song, lyrics: lyricSample(40), follow: true}

	_, coverH, _ := app.detailLayout(app.width, app.bodyHeight()-1)
	if coverH < 3 {
		t.Fatalf("测试尺寸下应有封面块，实际高度 %d", coverH)
	}
	// 第 0 行是窄屏顶部导航，第 1 行是详情页头，封面块从第 2 行开始。
	firstRow := 2

	frame1 := app.viewContent()
	if len(app.frameImages) != 1 {
		t.Fatalf("首帧应登记 1 张封面图，实际 %d 张", len(app.frameImages))
	}
	baseRows := coverBandRows(frame1, firstRow, coverH)
	if len(baseRows) != coverH {
		t.Fatalf("未能取到封面覆盖行: %d", len(baseRows))
	}

	var prevFrame string
	for i := 1; i <= 3; i++ {
		app.anim++
		fake.status.Position = time.Duration(10+i) * time.Second
		frame := app.viewContent()
		if len(app.frameImages) != 1 {
			t.Fatalf("第 %d 帧应保持 1 张封面图，实际 %d 张", i, len(app.frameImages))
		}
		gotRows := coverBandRows(frame, firstRow, coverH)
		for r := range baseRows {
			if gotRows[r] != baseRows[r] {
				t.Fatalf("第 %d 帧封面第 %d 行发生变化: %q -> %q", i, r, baseRows[r], gotRows[r])
			}
		}
		if prevFrame != "" && frame == prevFrame {
			t.Fatalf("第 %d 帧播放进度/跳动指示应让画面有变化", i)
		}
		prevFrame = frame
	}
}

// TestNowPlayingPlaybackKeepsCoverRowsStatic 校验播放页封面模式下，进度条/时间/状态
// 画在封面带下方，播放中不会每帧重发封面导致闪烁。
func TestNowPlayingPlaybackKeepsCoverRowsStatic(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]
	app.width, app.height = 80, 40
	app.imgProto = imgIterm
	app.coverImages[song.Key()] = gradientImage(120, 120)
	fake := &fakePlayer{status: media.Status{
		State: media.StatePlaying, Song: &song,
		Position: 10 * time.Second, Duration: 200 * time.Second, Volume: 0.7,
	}}
	app.player = fake
	raw := lyricSample(40)
	app.now = nowPane{open: true, song: song, raw: raw, timeline: lyricTimeline(raw)}

	stageH := nowStageH(app.bodyHeight() - 1)
	if stageH < 5 {
		t.Fatalf("测试尺寸下应有封面舞台，实际高度 %d", stageH)
	}
	// 第 0 行是窄屏顶部导航，第 1 行是播放页头，封面舞台从第 2 行开始。
	firstRow := 2

	frame1 := app.viewContent()
	if len(app.frameImages) != 1 {
		t.Fatalf("首帧应登记 1 张封面图，实际 %d 张", len(app.frameImages))
	}
	baseRows := coverBandRows(frame1, firstRow, stageH)
	if len(baseRows) != stageH {
		t.Fatalf("未能取到封面覆盖行: %d", len(baseRows))
	}

	for i := 1; i <= 3; i++ {
		app.anim++
		fake.status.Position = time.Duration(10+i) * time.Second
		frame := app.viewContent()
		if len(app.frameImages) != 1 {
			t.Fatalf("第 %d 帧应保持 1 张封面图，实际 %d 张", i, len(app.frameImages))
		}
		gotRows := coverBandRows(frame, firstRow, stageH)
		for r := range baseRows {
			if gotRows[r] != baseRows[r] {
				t.Fatalf("第 %d 帧封面第 %d 行发生变化: %q -> %q", i, r, baseRows[r], gotRows[r])
			}
		}
	}
	if !strings.Contains(frame1, "播放中") {
		t.Fatal("播放页应展示播放状态")
	}
}
