package ui

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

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

// applyArtOverlayAndCommit 模拟真实终端写出：渲染后立即提交放置状态。
// 真实运行时由 ArtWriter 在实际写出含发图序列的帧时提交。
func applyArtOverlayAndCommit(app *App, frame string) string {
	out := app.applyArtOverlay(frame)
	app.commitArtFrame([]byte(out))
	return out
}

// TestParseImageMode 校验命令行 / 环境变量的协议取值解析。
func TestParseImageMode(t *testing.T) {
	cases := map[string]imageProtocol{
		"kitty":    imgKitty,
		"KITTY":    imgKitty,
		"iterm":    imgIterm,
		"iterm2":   imgIterm,
		"inline":   imgIterm,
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
	if (imgKitty).String() != "kitty" || (imgIterm).String() != "iterm2" || (imgOff).String() != "off" || (imgQuadrant).String() != "quadrant" {
		t.Fatal("协议名称不符合预期")
	}
}

// TestDetectImageProtocolWezTerm 校验 WezTerm 走 iTerm2 内联图协议而不是 Kitty 协议。
func TestDetectImageProtocolWezTerm(t *testing.T) {
	t.Setenv("TMUX", "")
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
	if got := app.thumb("k", "kugou", 9, 3); strings.Contains(strings.Join(got, ""), "\x1b[38;2") {
		t.Fatal("关闭封面后不应再用真实封面图")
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

// TestApplyArtOverlayKitty 校验 Kitty 协议：首次发图、位置不变不重发、离屏按 id 删除。
func TestApplyArtOverlayKitty(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgKitty
	app.coverImages["k"] = gradientImage(120, 120)
	frame := "line0\n" + "╭" + imgSentinel + "──╮" + "\nline2"

	app.artReqs = []artRequest{{key: "k", cols: 6, rows: 2}}
	out := applyArtOverlayAndCommit(app, frame)
	if strings.Contains(out, imgSentinel) {
		t.Fatal("哨兵应被替换掉")
	}
	if !strings.Contains(out, "\x1b_Ga=T,f=100,i=1") || !strings.Contains(out, "C=1,q=2") {
		t.Fatalf("应输出不移动光标、不回包的 Kitty 传输序列: %q", out)
	}
	// 发图定位在占位块左上角（第 2 行第 2 列），并用保存/恢复光标包住。
	if !strings.Contains(out, "\x1b[2;2H") || !strings.HasPrefix(out[len("line0\n╭──╮\nline2"):], "\x1b7") ||
		!strings.HasSuffix(out, "\x1b8") {
		t.Fatalf("发图应附在帧尾、按绝对坐标定位并保存/恢复光标: %q", out)
	}
	if len(app.imgPlaced) != 1 || app.imgPlaced["k|6x2"].id != 1 || app.imgPlaced["k|6x2"].key != "k" {
		t.Fatalf("应记录已放置图像: %+v", app.imgPlaced)
	}

	// 同一位置再次渲染：只抹掉哨兵，不重发图片。
	app.artReqs = []artRequest{{key: "k", cols: 6, rows: 2}}
	out2 := applyArtOverlayAndCommit(app, frame)
	if strings.Contains(out2, "a=T") {
		t.Fatal("位置未变时不应重发图像")
	}
	if strings.Contains(out2, imgSentinel) {
		t.Fatal("哨兵应被清掉")
	}
	if out2 != "line0\n╭──╮\nline2" {
		t.Fatalf("无需重发时不应附加控制序列: %q", out2)
	}

	// 换页后不再显示封面：插入删除序列。
	out3 := applyArtOverlayAndCommit(app, "plain frame")
	if !strings.Contains(out3, "a=d,d=I,i=1") {
		t.Fatalf("离屏时应删除已画的图像: %q", out3)
	}
	if len(app.imgPlaced) != 0 {
		t.Fatal("删除后应清空放置记录")
	}
}

// TestApplyArtOverlayKittyMultiple 校验一帧多图：各自独立 id、位置与删除。
func TestApplyArtOverlayKittyMultiple(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgKitty
	app.coverImages["a"] = gradientImage(80, 80)
	app.coverImages["b"] = gradientImage(80, 80)
	frame := "top\n" + "x" + artSentinel(0) + "yy" + "\nmid\n" + artSentinel(1) + "zzz"

	app.artReqs = []artRequest{{key: "a", cols: 4, rows: 2}, {key: "b", cols: 5, rows: 3}}
	out := applyArtOverlayAndCommit(app, frame)
	if strings.Count(out, "a=T,f=100") != 2 {
		t.Fatalf("两张图都应发送传输序列: %q", out)
	}
	if !strings.Contains(out, "\x1b[2;2H") || !strings.Contains(out, "\x1b[4;1H") {
		t.Fatalf("两张图应分别定位到各自占位位置: %q", out)
	}
	if len(app.imgPlaced) != 2 {
		t.Fatalf("应记录两张已放置图像，实际 %+v", app.imgPlaced)
	}

	// 只剩第二张图时（位置不变），只删除第一张的 id，第二张不重发。
	firstID := app.imgPlaced["a|4x2"].id
	app.artReqs = []artRequest{{key: "b", cols: 5, rows: 3}}
	out2 := applyArtOverlayAndCommit(app, "top\n\nmid\n"+artSentinel(0)+"zzz")
	if strings.Contains(out2, "a=T") {
		t.Fatalf("仍在屏幕上的图不应重发: %q", out2)
	}
	if !strings.Contains(out2, "a=d,d=I,i="+itoa(firstID)) {
		t.Fatalf("应删除已离屏的第一张图 id=%d: %q", firstID, out2)
	}
	if len(app.imgPlaced) != 1 {
		t.Fatalf("删除后应只剩第二张图: %+v", app.imgPlaced)
	}
}

// TestThumbKittyUsesPlaceholder 校验 Kitty 模式下缩略图输出零宽占位，整帧后由 overlay 发图。
func TestThumbKittyUsesPlaceholder(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgKitty
	app.coverImages["k"] = gradientImage(80, 80)

	lines := app.thumb("k", "kugou", 8, 4)
	if len(lines) != 4 {
		t.Fatalf("Kitty 缩略图应有 4 行，实际 %d", len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w != 8 {
			t.Fatalf("第 %d 行宽 %d，期望 8（哨兵应为零宽）", i, w)
		}
	}
	if len(app.artReqs) != 1 || app.artReqs[0].key != "k" || app.artReqs[0].cols != 8 || app.artReqs[0].rows != 4 {
		t.Fatalf("应登记一次 8x4 的缩略图请求: %+v", app.artReqs)
	}
	out := applyArtOverlayAndCommit(app, strings.Join(lines, "\n"))
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("最终输出不应残留哨兵控制字符")
	}
	if !strings.Contains(out, "a=T,f=100,i=1") || !strings.Contains(out, "\x1b[1;1H") {
		t.Fatalf("缩略图应在原位发出 Kitty 序列: %q", out)
	}
	if len(app.imgPlaced) != 1 {
		t.Fatalf("应记录缩略图放置: %+v", app.imgPlaced)
	}
}

// TestDiscoverThumbsUseKitty 校验推荐页的歌单缩略图在 Kitty 模式下每张都能发图，且重复渲染不重发。
func TestDiscoverThumbsUseKitty(t *testing.T) {
	app := newTestApp(t)
	app.width, app.height = 120, 34
	app.tab = TabDiscover
	app.imgProto = imgKitty
	shotDiscover(app, shotSongs())

	out := app.View()
	app.commitArtFrame([]byte(out))
	if n := strings.Count(out, "a=T,f=100"); n < 3 {
		t.Fatalf("推荐页多张歌单缩略图应发出 Kitty 序列，实际 %d 次", n)
	}
	if strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("最终帧不应残留哨兵")
	}
	if len(app.imgPlaced) < 3 {
		t.Fatalf("应记录多张图放置: %+v", app.imgPlaced)
	}
	again := app.View()
	app.commitArtFrame([]byte(again))
	if strings.Contains(again, "a=T") {
		t.Fatalf("画面未变时不应重复发图: %q", again)
	}
}

// TestApplyArtOverlayKittyCellBoundResend 校验 WezTerm 这类单元格绑定终端在覆盖行重绘后会补发图像。
func TestApplyArtOverlayKittyCellBoundResend(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgKitty
	app.imgCellBound = true
	app.coverImages["k"] = gradientImage(80, 80)

	frame1 := "a\n" + artSentinel(0) + "bb\nc"
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out1 := applyArtOverlayAndCommit(app, frame1)
	if strings.Count(out1, "a=T,f=100") != 1 {
		t.Fatalf("首帧应发送图像: %q", out1)
	}

	// 覆盖行内容变化：同一位置也要补发（先删旧 id 再发新 id）。
	frame2 := "a\n" + artSentinel(0) + "XX\nc"
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out2 := applyArtOverlayAndCommit(app, frame2)
	if !strings.Contains(out2, "a=d,d=I,i=1") || strings.Count(out2, "a=T,f=100") != 1 {
		t.Fatalf("覆盖行重绘后应补发图像: %q", out2)
	}

	// 行内容没变时不再重发。
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out3 := applyArtOverlayAndCommit(app, frame2)
	if strings.Contains(out3, "a=T") {
		t.Fatalf("内容未变不应补发: %q", out3)
	}
}

// TestArtWriterCommitsOnImageFrame 校验图像放置状态只在真正写出含发图序列的帧时提交，
// 防止 Bubble Tea 合并多帧时丢掉某帧的发图序列却把状态记成已放置。
func TestArtWriterCommitsOnImageFrame(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgIterm
	app.coverImages["k"] = gradientImage(80, 80)
	frame := "a\n" + artSentinel(0) + "bb\nc"

	// 第一帧渲染了发图序列，但假设它被 Bubble Tea 的下一帧覆盖、没真正写出。
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	app.applyArtOverlay(frame)
	if len(app.imgPlaced) != 0 {
		t.Fatal("未真正写出时不应记录放置状态")
	}

	// 下一帧仍必须带发图序列，不能因为上一帧"以为发出去了"而漏图。
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out := app.applyArtOverlay(frame)
	if !strings.Contains(out, "1337;File=inline=1") {
		t.Fatalf("未提交前下一帧应重新发图: %q", out)
	}

	// 写出不含发图序列的内容（清屏、光标控制等）不提交状态。
	app.commitArtFrame([]byte("\x1b[2J"))
	if len(app.imgPlaced) != 0 {
		t.Fatal("不含发图序列的写出不应提交状态")
	}

	// 通过 ArtWriter 真正写出这一帧才提交，并原样透传字节。
	var buf bytes.Buffer
	w := app.ArtWriter(&buf)
	if _, err := w.Write([]byte(out)); err != nil {
		t.Fatal(err)
	}
	if buf.String() != out {
		t.Fatalf("ArtWriter 应原样透传输出")
	}
	if len(app.imgPlaced) != 1 || app.imgPlaced["k|4x2"].key != "k" {
		t.Fatalf("写出含发图序列的帧后应提交放置状态: %+v", app.imgPlaced)
	}

	// 提交后同一画面不再重复发图。
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	if again := app.applyArtOverlay(frame); strings.Contains(again, "1337;File") {
		t.Fatalf("已提交后不应重复发图: %q", again)
	}
}

// TestApplyArtOverlayIterm 校验 iTerm2 内联图协议（WezTerm / iTerm2）的发图序列与离屏处理。
func TestApplyArtOverlayIterm(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgIterm
	app.coverImages["k"] = gradientImage(120, 120)
	frame := "line0\n" + "╭" + imgSentinel + "──╮" + "\nline2"

	app.artReqs = []artRequest{{key: "k", cols: 6, rows: 2}}
	out := applyArtOverlayAndCommit(app, frame)
	if strings.Contains(out, imgSentinel) || strings.ContainsAny(out, "\x0e\x0f") {
		t.Fatal("哨兵应被替换掉")
	}
	wantSeq := "\x1b]1337;File=inline=1;width=6;height=2;doNotMoveCursor=1:"
	if !strings.Contains(out, wantSeq) || !strings.HasSuffix(out, "\x07\x1b8\x1b[?25l") {
		t.Fatalf("应输出 iTerm2 内联图序列并以 BEL 结束、结束后恢复隐藏光标: %q", out)
	}
	if strings.Contains(out, "a=T") || strings.Contains(out, "a=d") {
		t.Fatalf("iTerm2 模式不应出现 Kitty 控制序列: %q", out)
	}
	tail := out[len("line0\n╭──╮\nline2"):]
	// WezTerm 隐藏光标时内联图会错位，发图前需临时显示光标（?25h）。
	if !strings.HasPrefix(tail, "\x1b[?25h\x1b7") {
		t.Fatalf("发图应附在帧尾、先显示光标再保存光标: %q", out)
	}
	if !strings.Contains(out, "\x1b[2;2H") {
		t.Fatalf("发图应按绝对坐标定位: %q", out)
	}
	if len(app.imgPlaced) != 1 || app.imgPlaced["k|6x2"].key != "k" {
		t.Fatalf("应记录已放置图像: %+v", app.imgPlaced)
	}

	// 同一位置再次渲染：不重发。
	app.artReqs = []artRequest{{key: "k", cols: 6, rows: 2}}
	out2 := applyArtOverlayAndCommit(app, frame)
	if strings.Contains(out2, "1337;File") {
		t.Fatal("位置未变时不应重发图像")
	}
	if out2 != "line0\n╭──╮\nline2" {
		t.Fatalf("无需重发时不应附加控制序列: %q", out2)
	}

	// 换页后离屏：iTerm2 没有按 id 删除的序列，直接不再发图。
	out3 := applyArtOverlayAndCommit(app, "plain frame")
	if out3 != "plain frame" {
		t.Fatalf("iTerm2 模式离屏不应附加删除序列: %q", out3)
	}
	if len(app.imgPlaced) != 0 {
		t.Fatal("离屏后应清空放置记录")
	}
}

// TestApplyArtOverlayItermCellBoundResend 校验 iTerm2 模式下覆盖行重绘会原位补发图像。
func TestApplyArtOverlayItermCellBoundResend(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgIterm
	app.imgCellBound = true
	app.coverImages["k"] = gradientImage(80, 80)

	frame1 := "a\n" + artSentinel(0) + "bb\nc"
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out1 := applyArtOverlayAndCommit(app, frame1)
	if strings.Count(out1, "1337;File=inline=1") != 1 {
		t.Fatalf("首帧应发送图像: %q", out1)
	}

	frame2 := "a\n" + artSentinel(0) + "XX\nc"
	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out2 := applyArtOverlayAndCommit(app, frame2)
	if strings.Count(out2, "1337;File=inline=1") != 1 || strings.Contains(out2, "a=d") {
		t.Fatalf("覆盖行重绘后应原位补发图像且不带删除序列: %q", out2)
	}

	app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
	out3 := applyArtOverlayAndCommit(app, frame2)
	if strings.Contains(out3, "1337;File") {
		t.Fatalf("内容未变不应补发: %q", out3)
	}
}

// TestArtOverlayResendNotSkippedByDiffRenderer 校验补发同一张图时帧尾控制序列与上一帧不同。
// Bubble Tea 的逐行差量渲染会整行跳过与上一帧相同的行（含行尾控制序列），
// 若补发序列完全一样就会被丢掉，被重绘行擦掉的图像补不回来（屏幕上出现横向黑带）。
func TestArtOverlayResendNotSkippedByDiffRenderer(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgIterm
	app.imgCellBound = true
	app.coverImages["k"] = gradientImage(80, 80)

	// 模拟标准渲染器：只有与上一帧不同的行才会真正写到终端。
	var last []string
	flush := func(body string) string {
		app.artReqs = []artRequest{{key: "k", cols: 4, rows: 2}}
		frame := "top\n" + artSentinel(0) + "    \n" + body + "\n    \nfoot"
		out := applyArtOverlayAndCommit(app, frame)
		lines := strings.Split(out, "\n")
		var written strings.Builder
		for i, line := range lines {
			if i < len(last) && last[i] == line {
				continue
			}
			written.WriteString(line)
		}
		last = lines
		return written.String()
	}

	if got := flush("00:43"); strings.Count(got, "1337;File=inline=1") != 1 {
		t.Fatalf("首帧应发送图像: %q", got)
	}
	// 进度行变化导致覆盖行重绘，需要补发；补发序列必须真的写到终端。
	if got := flush("00:44"); strings.Count(got, "1337;File=inline=1") != 1 {
		t.Fatalf("覆盖行重绘后的补发不应被差量渲染跳过: %q", got)
	}
	if got := flush("00:45"); strings.Count(got, "1337;File=inline=1") != 1 {
		t.Fatalf("再次补发不应被差量渲染跳过: %q", got)
	}
}

// TestApplyArtOverlayQuadrantStripsSentinel 校验非 Kitty 模式下哨兵只被抹掉，不输出图形序列。
func TestApplyArtOverlayQuadrantStripsSentinel(t *testing.T) {
	app := newTestApp(t)
	app.imgProto = imgQuadrant
	out := applyArtOverlayAndCommit(app, "a"+imgSentinel+"b")
	if out != "ab" {
		t.Fatalf("象限块模式应直接去掉哨兵，实际 %q", out)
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

	out := app.View()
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
	if !strings.Contains(joined, "▌") {
		t.Fatal("选中的歌单卡片应带强调竖条")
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
	app.imgCellBound = true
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

	frame1 := app.View()
	app.commitArtFrame([]byte(frame1))
	if n := strings.Count(frame1, "1337;File=inline=1"); n != 1 {
		t.Fatalf("首帧应发送封面图，实际发送 %d 次", n)
	}
	baseRows := coverBandRows(frame1, firstRow, coverH)
	if len(baseRows) != coverH {
		t.Fatalf("未能取到封面覆盖行: %d", len(baseRows))
	}

	var prevFrame string
	for i := 1; i <= 3; i++ {
		app.anim++
		fake.status.Position = time.Duration(10+i) * time.Second
		frame := app.View()
		app.commitArtFrame([]byte(frame))
		if strings.Contains(frame, "1337;File=inline=1") {
			t.Fatalf("第 %d 帧封面覆盖行未变化，不应重发整张封面（否则会闪烁）", i)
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
	app.imgCellBound = true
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

	frame1 := app.View()
	app.commitArtFrame([]byte(frame1))
	if n := strings.Count(frame1, "1337;File=inline=1"); n != 1 {
		t.Fatalf("首帧应发送封面图，实际发送 %d 次", n)
	}
	baseRows := coverBandRows(frame1, firstRow, stageH)
	if len(baseRows) != stageH {
		t.Fatalf("未能取到封面覆盖行: %d", len(baseRows))
	}

	for i := 1; i <= 3; i++ {
		app.anim++
		fake.status.Position = time.Duration(10+i) * time.Second
		frame := app.View()
		app.commitArtFrame([]byte(frame))
		if strings.Contains(frame, "1337;File=inline=1") {
			t.Fatalf("第 %d 帧封面覆盖行未变化，不应重发整张封面（否则会闪烁）", i)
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
