// Command music-tui 是一个多源音乐 TUI 播放器。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
	"music_demo/internal/store"
	"music_demo/internal/ui"
)

// version 由发布流程通过 -ldflags "-X main.version=..." 注入，默认用于本地构建。
var version = "0.0.4"

func main() {
	var (
		dbPath   = flag.String("db", "", "SQLite 数据库路径（默认放在用户配置目录）")
		cacheDir = flag.String("cache-dir", "", "音频缓存目录（默认放在用户缓存目录）")
		volume   = flag.Float64("volume", -1, "初始音量 0~1（默认沿用上次设置）")
		check    = flag.Bool("check", false, "只做接口与数据库自检，不启动 TUI")
		play     = flag.Bool("play", false, "配合 --check 额外验证 取流→缓存→解码→播放（会短暂出声）")
		showVer  = flag.Bool("version", false, "输出版本号后退出")
		cover    = flag.String("cover", "auto", "专辑封面：auto 有真封面图时渲染，off 不用真图只用字符封面")
		image    = flag.String("image", "auto", "封面高清图协议：auto 自动探测 / kitty / iterm2 / sixel / quadrant 象限块 / off 关闭（也可用环境变量 MUSIC_TUI_IMAGE）")
	)
	flag.Parse()

	if *showVer {
		fmt.Println("music-tui", version)
		return
	}

	cat := catalog.New()
	if *check {
		if err := runCheck(cat, *play); err != nil {
			log.Fatal(err)
		}
		return
	}

	paths, err := resolvePaths(*dbPath, *cacheDir)
	if err != nil {
		log.Fatal(err)
	}

	db, err := store.Open(paths.DB)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	cache, err := media.NewCache(paths.CacheDir, 30)
	if err != nil {
		log.Fatal(err)
	}

	player := media.NewPlayer(cat, cache, resolveVolume(*volume, db))
	defer player.Close()
	// 启动时探测音频设备，失败原因会显示在界面初始提示里。
	_ = player.Preflight()

	app := ui.New(cat, db, player)

	// 封面模式：真实封面用图形协议或字符流渲染；Kitty / iTerm2 / Sixel 都交给
	// Bubble Tea v2 的 View.Images 统一定位与重绘。
	switch strings.ToLower(strings.TrimSpace(*cover)) {
	case "off", "none":
		app.SetCoverArt(false)
	default:
		// 终端图像协议：auto 时优先读环境变量，再按 TERM / TERM_PROGRAM 探测。
		mode := strings.TrimSpace(*image)
		if strings.EqualFold(mode, "auto") || mode == "" {
			if env := strings.TrimSpace(os.Getenv("MUSIC_TUI_IMAGE")); env != "" {
				mode = env
			}
		}
		app.SetImageMode(mode)
	}

	// 普通终端由 v2 按 View.Images 统一绘制封面（Kitty / iTerm2 / Sixel）；
	// WezTerm/ConPTY 的 iTerm2 通道由 OutputWriter 在每帧文本后追加带光标可见
	// 切换的发图序列。
	opts := append([]tea.ProgramOption{tea.WithOutput(app.OutputWriter(os.Stdout))}, app.ImageOptions()...)
	program := tea.NewProgram(app, opts...)
	if _, err := program.Run(); err != nil {
		log.Fatal(err)
	}
}

type paths struct {
	DB       string
	CacheDir string
}

// resolvePaths 计算数据库与缓存的默认位置。
func resolvePaths(dbPath, cacheDir string) (paths, error) {
	configRoot, err := os.UserConfigDir()
	if err != nil {
		configRoot = "."
	}
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		cacheRoot = os.TempDir()
	}

	configDir := filepath.Join(configRoot, "music-tui")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return paths{}, fmt.Errorf("创建配置目录失败: %w", err)
	}

	result := paths{
		DB:       dbPath,
		CacheDir: cacheDir,
	}
	if result.DB == "" {
		result.DB = filepath.Join(configDir, "library.db")
	}
	if result.CacheDir == "" {
		result.CacheDir = filepath.Join(cacheRoot, "music-tui", "audio")
	}
	return result, nil
}

// resolveVolume 优先级：命令行 > 上次设置 > 默认 0.7。
func resolveVolume(flagValue float64, db *store.Store) float64 {
	if flagValue >= 0 && flagValue <= 1 {
		return flagValue
	}
	if raw := db.Setting("volume"); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 && v <= 1 {
			return v
		}
	}
	return 0.7
}

// runCheck 在临时数据库上验证搜索、取流、榜单与本地库读写。
// play=true 时额外跑一遍完整播放链路（会出声）。
func runCheck(cat *catalog.Catalog, play bool) error {
	dir, err := os.MkdirTemp("", "music-tui-check")
	if err != nil {
		return fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(dir)

	db, err := store.Open(filepath.Join(dir, "check.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	fmt.Println("== 本地库 ==")
	fmt.Println("  路径:", db.Path())

	fmt.Println("\n== 多源搜索「周杰伦」 ==")
	songs, errs, err := cat.Search(ctx, "", "周杰伦", 5)
	if err != nil {
		return err
	}
	perSource := map[string]int{}
	for _, song := range songs {
		perSource[song.SourceName]++
	}
	for _, src := range cat.Sources() {
		if n, ok := perSource[src.Name]; ok {
			fmt.Printf("  %-8s %d 首\n", src.Name, n)
		}
	}
	for _, e := range errs {
		fmt.Printf("  [失败] %s: %s\n", e.Source, e.Message)
	}
	if len(songs) == 0 {
		return fmt.Errorf("聚合搜索没有结果")
	}

	first := songs[0]
	fmt.Println("\n== 播放地址 ==")
	reportStream(ctx, cat, first)

	fmt.Println("\n== 排行榜（酷狗） ==")
	lists, err := cat.TopLists(ctx, "kugou")
	if err != nil {
		fmt.Println("  [失败]", err)
	} else if len(lists) > 0 {
		fmt.Printf("  榜单数 %d，第一个: %s\n", len(lists), lists[0].Name)
		if top, topErr := cat.TopListSongs(ctx, "kugou", lists[0].ID, 5); topErr != nil {
			fmt.Println("  [失败]", topErr)
		} else if len(top) > 0 {
			// 榜单里常是付费 hash，顺便验证同源/跨源回退。
			fmt.Printf("  首曲: %s - %s\n", top[0].Title(), top[0].Singer())
			reportStream(ctx, cat, top[0])
		}
	}

	fmt.Println("\n== 历史 / 收藏 ==")
	if err := db.AddHistory(first); err != nil {
		return err
	}
	if _, err := db.ToggleFavorite(first); err != nil {
		return err
	}
	history, err := db.History(5)
	if err != nil {
		return err
	}
	favorites, err := db.Favorites()
	if err != nil {
		return err
	}
	fmt.Printf("  历史 %d 条，收藏 %d 条（%s）\n", len(history), len(favorites), favorites[0].Song.Title())

	if play {
		if err := checkPlayback(ctx, cat, dir, first); err != nil {
			fmt.Println("\n== 播放链路 ==")
			fmt.Println("  [失败]", err)
			return err
		}
	}

	fmt.Println("\n自检通过。")
	return nil
}

// reportStream 打印一首歌的播放地址，自动换源时额外说明原因。
func reportStream(ctx context.Context, cat *catalog.Catalog, song catalog.Song) {
	fmt.Printf("  %s - %s [%s]\n", song.Title(), song.Singer(), song.Badge())
	info, err := cat.ResolveStream(ctx, song)
	if err != nil {
		fmt.Println("  [失败]", err)
		return
	}
	fmt.Println("  url:", shortURL(info.URL))
	if info.Swapped() {
		fmt.Println("  [回退]", info.Note())
	}
}

// checkPlayback 完整跑一遍 取流 → 下载缓存 → 解码 → 音频输出。
func checkPlayback(ctx context.Context, cat *catalog.Catalog, dir string, song catalog.Song) error {
	fmt.Println("\n== 播放链路 ==")

	cache, err := media.NewCache(filepath.Join(dir, "audio"), 3)
	if err != nil {
		return err
	}
	player := media.NewPlayer(cat, cache, 0.5)
	defer player.Close()

	if err := player.Preflight(); err != nil {
		return fmt.Errorf("音频设备不可用: %w", err)
	}
	fmt.Println("  音频设备: OK")

	player.Play(ctx, song)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		st := player.Status()
		switch st.State {
		case media.StatePlaying:
			fmt.Printf("  播放中: %s（时长 %s，解码 %s）\n", st.Song.Title(),
				st.Duration.Round(time.Second), st.Engine)
			player.Stop()
			return nil
		case media.StateError:
			return fmt.Errorf("%s", st.Message)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("播放超时: %s", player.Status().Message)
}

func shortURL(url string) string {
	if len(url) <= 88 {
		return url
	}
	return url[:88] + "..."
}
