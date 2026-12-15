package ui

import (
	"image"
	"image/color"
	"testing"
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
