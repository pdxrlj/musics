package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/guohuiyuan/music-lib/model"
	"github.com/muesli/termenv"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

// TestWriteScreenshots 渲染各页面并写成 SVG，供 README 使用。
// 默认跳过，需要时指定输出目录：
//
//	TUI_SHOT_DIR=docs go test ./internal/ui -run TestWriteScreenshots
func TestWriteScreenshots(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("TUI_SHOT_DIR"))
	if dir == "" {
		t.Skip("未设置 TUI_SHOT_DIR，跳过截图生成")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建输出目录失败: %v", err)
	}

	// 测试环境的 stdout 不是终端，颜色会被降级成黑白的，这里强制真彩色与深色主题。
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)

	for _, scene := range shotScenes() {
		app := newTestApp(t)
		scene.setup(app)
		frame := shotRender(app, scene.width, scene.height)
		svg := shotSVG(parseShotFrame(frame, scene.width, scene.height), 20, 42, "#0f1116")
		path := filepath.Join(dir, scene.name+".svg")
		if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", path, err)
		}
		t.Logf("%s：%d 列 × %d 行", path, scene.width, scene.height)
	}
}

type shotScene struct {
	name          string
	width, height int
	setup         func(app *App)
}

// shotRender 按 View 的拼装顺序渲染整屏，状态由场景直接注入。
func shotRender(app *App, w, h int) string {
	app.width, app.height = w, h
	out := lipgloss.JoinVertical(lipgloss.Left,
		app.viewHeader(),
		app.viewBody(),
		app.viewPlayerBar(),
		app.viewStatusBar(),
	)
	return fitLines(clipLines(out, w), h)
}

func shotScenes() []shotScene {
	return []shotScene{
		{
			name: "search", width: 120, height: 34,
			setup: func(app *App) {
				app.tab = TabSearch
				app.search.keyword = "周杰伦"
				app.search.input.SetValue("周杰伦")
				songs := shotSongs()
				app.search.raw = songs
				app.search.list.Set(songs)
				app.search.list.cursor = 1
				app.favorites[songs[1].Key()] = true
				app.queue.Set(songs, 1)
				shotPlaying(app, songs[1], 71*time.Second)
				shotCovers(app, songs)
			},
		},
		{
			name: "rank", width: 120, height: 34,
			setup: func(app *App) {
				app.tab = TabRank
				app.rank.lists = []model.TopList{
					{ID: hotListID, Name: "热门单曲"},
					{ID: "8888", Name: "酷狗TOP500"},
					{ID: "6666", Name: "酷狗飙升榜"},
					{ID: "2666", Name: "华语新歌榜"},
					{ID: "6669", Name: "每周推荐"},
				}
				app.rank.listName = "热门单曲"
				songs := shotSongs()
				app.rank.songs.Set(songs)
				app.rank.songs.cursor = 2
				app.favorites[songs[0].Key()] = true
				shotPlaying(app, songs[2], 128*time.Second)
				shotCovers(app, songs)
			},
		},
		{
			name: "nowplaying", width: 120, height: 36,
			setup: func(app *App) {
				app.tab = TabSearch
				songs := shotSongs()
				app.search.list.Set(songs)
				app.queue.Set(songs, 1)
				app.favorites[songs[1].Key()] = true
				app.now = nowPane{
					open:     true,
					song:     songs[1],
					raw:      shotLyrics(),
					timeline: lyricTimeline(shotLyrics()),
					loading:  false,
				}
				shotPlaying(app, songs[1], 71*time.Second)
				shotCovers(app, songs)
			},
		},
		{
			name: "detail", width: 130, height: 42,
			setup: func(app *App) {
				app.tab = TabSearch
				songs := shotSongs()
				app.search.list.Set(songs)
				app.detail = detailPane{
					open:     true,
					song:     songs[1],
					lyrics:   shotLyrics(),
					timeline: lyricTimeline(shotLyrics()),
					parsed:   true,
					follow:   true,
				}
				shotPlaying(app, songs[1], 71*time.Second)
				shotCovers(app, songs)
				app.syncDetailFollow(app.status)
			},
		},
	}
}

// shotPlaying 把界面状态设成「正在播放某首歌」。
func shotPlaying(app *App, song catalog.Song, pos time.Duration) {
	app.status = media.Status{
		State:    media.StatePlaying,
		Song:     &song,
		Position: pos,
		Duration: time.Duration(song.Duration) * time.Second,
		Volume:   0.7,
		Engine:   "mp3 320k",
	}
}

// shotCovers 为每首歌放一张渐变图，截图里就有真实的专辑封面。
func shotCovers(app *App, songs []catalog.Song) {
	for i, song := range songs {
		app.coverImages[song.Key()] = shotCoverArt(200, 200, i)
	}
}

// shotCoverArt 生成一张类似专辑封面的渐变图。
func shotCoverArt(w, h, seed int) image.Image {
	pairs := [][2][3]float64{
		{{28, 20, 46}, {226, 112, 86}},
		{{12, 28, 52}, {74, 150, 224}},
		{{42, 16, 44}, {206, 88, 168}},
		{{10, 36, 32}, {86, 204, 156}},
		{{44, 30, 10}, {238, 178, 84}},
	}
	dark, light := pairs[seed%len(pairs)][0], pairs[seed%len(pairs)][1]
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			// 从左上到右下的主体渐变，叠一层偏左上的光量。
			t := 0.15 + 0.7*(fx*0.7+fy*0.3)
			dx, dy := fx-0.35, fy-0.3
			glow := 1 - math.Sqrt(dx*dx+dy*dy)*1.8
			if glow < 0 {
				glow = 0
			}
			k := clampFloat(t+glow*glow*0.45, 0, 1)
			v := 1 - 0.3*math.Hypot(fx-0.5, fy-0.5)
			img.Set(x, y, color.RGBA{
				R: uint8(clampFloat((dark[0]+(light[0]-dark[0])*k)*v, 0, 255)),
				G: uint8(clampFloat((dark[1]+(light[1]-dark[1])*k)*v, 0, 255)),
				B: uint8(clampFloat((dark[2]+(light[2]-dark[2])*k)*v, 0, 255)),
				A: 255,
			})
		}
	}
	return img
}

// shotSongs 是截图用的示例曲目。
func shotSongs() []catalog.Song {
	items := []struct {
		sourceID, sourceName, badge string
		id, name, artist, album     string
		duration, bitrate           int
		ext                         string
	}{
		{"kugou", "酷狗音乐", "酷狗", "k1", "晴天", "周杰伦", "叶惠美", 269, 320, "mp3"},
		{"kugou", "酷狗音乐", "酷狗", "k2", "稻香", "周杰伦", "魔杰座", 223, 320, "mp3"},
		{"netease", "网易云音乐", "网易", "n1", "七里香", "周杰伦", "七里香", 299, 320, "mp3"},
		{"migu", "咪咕音乐", "咪咕", "m1", "夜曲", "周杰伦", "十一月的萧邦", 226, 320, "mp3"},
		{"qq", "QQ音乐", "QQ", "q1", "青花瓷", "周杰伦", "我很忙", 239, 320, "mp3"},
		{"soda", "汽水音乐", "汽水", "s1", "告白气球", "周杰伦", "周杰伦的床边故事", 215, 256, "m4a"},
		{"bilibili", "哔哩哔哩", "B站", "b1", "以父之名", "周杰伦", "叶惠美", 342, 192, "m4a"},
		{"kugou", "酷狗音乐", "酷狗", "k3", "手写的从前", "周杰伦", "哎呦，不错哦", 268, 320, "flac"},
		{"netease", "网易云音乐", "网易", "n2", "说好的幸福呢", "周杰伦", "魔杰座", 261, 320, "mp3"},
		{"migu", "咪咕音乐", "咪咕", "m2", "mojito", "周杰伦", "Mojito", 185, 320, "mp3"},
		{"qq", "QQ音乐", "QQ", "q2", "花海", "周杰伦", "魔杰座", 264, 320, "mp3"},
		{"kugou", "酷狗音乐", "酷狗", "k4", "最长的电影", "周杰伦", "我很忙", 232, 320, "mp3"},
		{"netease", "网易云音乐", "网易", "n3", "一路向北", "周杰伦", "十一月的萧邦", 253, 320, "mp3"},
		{"migu", "咪咕音乐", "咪咕", "m3", "不能说的秘密", "周杰伦", "不能说的秘密", 306, 320, "mp3"},
	}
	songs := make([]catalog.Song, 0, len(items))
	for i, it := range items {
		songs = append(songs, catalog.Song{
			SourceID:    it.sourceID,
			SourceName:  it.sourceName,
			SourceBadge: it.badge,
			Rank:        i + 1,
			Song: model.Song{
				ID: it.id, Name: it.name, Artist: it.artist, Album: it.album,
				Duration: it.duration, Bitrate: it.bitrate, Ext: it.ext,
			},
		})
	}
	return songs
}

// shotLyrics 返回一段带时间戳的示例歌词。
func shotLyrics() string {
	lines := []string{
		"晚风把街灯一盏盏点亮",
		"我抱着旧磁带走过小楼",
		"那年夏天的风又吹回来",
		"把没说出口的话吹散",
		"雨落在窗沿敲出节拍",
		"像我们写了一半的歌",
		"如果时间可以倒回转一圈",
		"我会把那句话再说一遍",
		"夜色把城市慢慢调低音量",
		"只剩心跳在耳边回响",
		"你说要去看很远的蓝",
		"我就把路都记在心里面",
		"后来风停了 雨也停了",
		"回忆却还在循环播放",
		"只好把这首歌写得更长",
		"直到有一天 能笑着唱完",
	}
	var b strings.Builder
	for i, line := range lines {
		sec := 8 + i*13
		fmt.Fprintf(&b, "[%02d:%02d.00]%s\n", sec/60, sec%60, line)
	}
	return b.String()
}
