package ui

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"music_demo/internal/media"
)

// solidImage 生成一张纯色测试图。
func solidImage(w, h int, c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

// TestRenderCoverImageFillsCells 校验半块字符画的行列数与显示宽度。
func TestRenderCoverImageFillsCells(t *testing.T) {
	rows := renderCoverImage(solidImage(64, 64, color.RGBA{R: 200, G: 40, B: 90, A: 255}), 12, 4)
	if len(rows) != 4 {
		t.Fatalf("应有 4 行，实际 %d 行", len(rows))
	}
	for i, row := range rows {
		if w := styledWidth(row); w != 12 {
			t.Fatalf("第 %d 行宽 %d，期望 12 列", i, w)
		}
		if !strings.Contains(row, "▀") {
			t.Fatalf("第 %d 行应使用半块字符：%q", i, row)
		}
	}
	// 纯色图上下两半颜色一致，前景色应是 (200,40,90)。
	if !strings.Contains(rows[0], "38;2;200;40;90") {
		t.Fatalf("颜色没有传递到终端序列：%q", rows[0])
	}
}

// TestRenderCoverBoxKeepsSize 校验封面框的宽高与 ASCII 版一致，布局不会被打乱。
func TestRenderCoverBoxKeepsSize(t *testing.T) {
	img := solidImage(300, 300, color.RGBA{R: 20, G: 160, B: 120, A: 255})
	for _, size := range [][2]int{{40, 18}, {30, 14}, {26, 12}, {24, 10}, {11, 5}} {
		lines := renderCoverBox(img, size[0], size[1])
		if len(lines) != size[1] {
			t.Fatalf("%v: 行数 %d，期望 %d", size, len(lines), size[1])
		}
		for i, line := range lines {
			if w := styledWidth(line); w != size[0] {
				t.Fatalf("%v: 第 %d 行宽 %d，期望 %d", size, i, w, size[0])
			}
		}
	}
	if renderCoverBox(image.NewRGBA(image.Rect(0, 0, 0, 0)), 20, 8) != nil {
		t.Fatal("空图片应返回 nil，交给 ASCII 兜底")
	}
}

// TestCoverBoxPrefersAlbumArt 校验拿到图后用半块真彩画，没图时退回按来源画的 ASCII 封面。
func TestCoverBoxPrefersAlbumArt(t *testing.T) {
	app := newTestApp(t)
	song := sampleSongs()[0]

	ascii := strings.Join(app.coverBox(song, 24, 10), "\n")
	if strings.Contains(ascii, "▀") {
		t.Fatal("还没有封面图时不该出现半块字符")
	}

	app.coverImages[song.Key()] = solidImage(200, 200, color.RGBA{R: 240, G: 200, B: 60, A: 255})
	art := strings.Join(app.coverBox(song, 24, 10), "\n")
	if !strings.Contains(art, "▀") {
		t.Fatal("有封面图时应画真实专辑封面")
	}
	if lines := app.coverBox(song, 24, 10); len(lines) != 10 {
		t.Fatalf("封面应为 10 行，实际 %d", len(lines))
	}
}

// TestDetailShowsParticleVisual 校验详情页左侧用粒子圆盘（不再画专辑封面），整屏行数与宽度对齐。
func TestDetailShowsParticleVisual(t *testing.T) {
	app := newTestApp(t)
	songs := loadSample(app)
	song := songs[0]
	app.detail.open = true
	app.detail.song = song
	app.detail.loading = false
	app.detail.lyrics = lyricSample(30)
	app.detail.parsed = false
	app.status = media.Status{
		Song: &song, State: media.StatePlaying,
		Position: 20 * time.Second, Duration: 260 * time.Second, Volume: 0.6,
	}

	out := app.View()
	lines := strings.Split(out, "\n")
	if len(lines) != app.height {
		t.Fatalf("详情页应有 %d 行，实际 %d", app.height, len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w != app.width {
			t.Fatalf("第 %d 行宽 %d，期望 %d", i, w, app.width)
		}
	}
	if !strings.Contains(out, "╭") || !strings.Contains(out, "▀") {
		t.Fatal("详情页左侧应显示带框的粒子视觉盘")
	}
	if !strings.Contains(out, song.Title()) {
		t.Fatal("粒子盘旁边仍要有歌曲信息")
	}
}

// TestSharpeningBoostsEdges 校验锐化确实拉高边缘对比，让缩略图不至于糊成一片。
func TestSharpeningBoostsEdges(t *testing.T) {
	const cols, rows = 8, 3
	px := make([][3]float64, cols*rows)
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			v := 40.0
			if x >= cols/2 {
				v = 200.0
			}
			px[y*cols+x] = [3]float64{v, v, v}
		}
	}
	sharpenGrid(px, cols, rows, coverSharpen)

	left := px[1*cols+cols/2-1][0]
	right := px[1*cols+cols/2][0]
	if left >= 40 {
		t.Fatalf("边缘左侧应被压低，实际 %.1f", left)
	}
	if right <= 200 {
		t.Fatalf("边缘右侧应被拉高，实际 %.1f", right)
	}

	// 纯色区域锐化前后应该不变，不引入噪点。
	flat := make([][3]float64, cols*rows)
	for i := range flat {
		flat[i] = [3]float64{120, 120, 120}
	}
	sharpenGrid(flat, cols, rows, coverSharpen)
	for i, c := range flat {
		if c[0] != 120 || c[1] != 120 || c[2] != 120 {
			t.Fatalf("纯色区域第 %d 像素被改变: %v", i, c)
		}
	}
}

// TestCoverCacheRoundTrip 校验封面磁盘缓存按 URL 存取。
func TestCoverCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	url := "http://example.com/a.jpg"
	if _, err := readCoverCache(dir, url); err == nil {
		t.Fatal("空缓存目录不应读到内容")
	}
	writeCoverCache(dir, url, []byte("png-bytes"))
	raw, err := readCoverCache(dir, url)
	if err != nil || string(raw) != "png-bytes" {
		t.Fatalf("缓存读写不一致: %q err=%v", raw, err)
	}
	if coverCachePath(dir, url) == coverCachePath(dir, url+"?v=2") {
		t.Fatal("不同 URL 应映射到不同缓存文件")
	}
}
