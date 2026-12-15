# music-tui

[![CI](https://github.com/pdxrlj/musics/actions/workflows/ci.yml/badge.svg)](https://github.com/pdxrlj/musics/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pdxrlj/musics)](https://github.com/pdxrlj/musics/releases)

在终端里搜歌、听歌的播放器。七个音乐平台的搜索结果聚在一屏，打开就有推荐歌单可逛（含汽水音乐的抖音热歌榜与推荐歌单），播放队列、歌词滚动、播放历史与收藏都在同一个界面里完成。

![推荐页](docs/screenshots/discover.png)

## 功能

- **推荐发现**：按来源浏览分类歌单，左栏分组分类、中栏歌单卡片（带高清封面缩略图）、右栏歌曲三栏联动。汽水音乐（抖音生态）额外提供「抖音热歌榜」与「汽水推荐歌单」两个入口，加上每日推荐、流行、华语等 13 个分类；酷狗、网易云、QQ、酷我同样支持分类歌单。咪咕与哔哩哔哩暂无推荐接口，会自动从来源列表里隐藏。
- **多源聚合搜索**：酷狗、网易云、QQ、酷我、咪咕、汽水、哔哩哔哩并发检索，结果按来源轮次交错排列，第一屏就能看到各平台的可选项。
- **取流回退**：某个 hash 被标成付费资源时，先在同源里找可播版本，再跨源找同名同曲，界面会提示实际播的是哪个版本。
- **播放与缓存**：音频下载到本地缓存后再播放，因此有精确时长、进度拖动和 seek；`m4a`/`aac` 会先转成 `flac`（需要 `ffmpeg`）。
- **排行榜**：榜单目录按平台分组（热门 / 特色榜 / 主题榜 / 曲风榜 / 地区榜…），右栏榜单信息头展示封面、更新频率、曲目数与简介；页头一排来源胶囊点击即换平台，左栏选榜、右栏选歌。
- **歌词**：解析 LRC 时间轴，逐句跟随高亮，可手动上下翻动。
- **历史与收藏**：SQLite 落盘，重启后仍在。
- **视觉**：深空蓝紫底色 + 极光渐变（紫罗兰 → 玫红 → 青），左侧固定导航栏（含 NOW PLAYING 卡片）、嵌标题圆角面板、键帽提示、来源彩色标记、金/银/铜奖牌序号、整宽渐变进度线 + 控制条的底部播放条。`正在播放` / `歌曲详情` 有真实封面时按终端能力画高清封面（外圈带从封面取色的渐变边框），没有封面时退回纯字符粒子视觉（旋转色相的粒子圆盘、环绕轨道粒子、上升音符与频谱律动条）。播放页的频谱来自真实音频 PCM 的 2048 点 FFT（32 段对数频带、快起慢落包络平滑），按频率沿青 → 紫 → 玫红渐变着色。
- **高清封面（终端图形协议）**：自动按终端选择协议——**kitty / Ghostty** 走 **Kitty 图形协议**（`C=1` 不移动光标、`q=2` 不回包、按 image id 精确删除），**WezTerm / iTerm2** 走 **iTerm2 内联图协议**（`\x1b]1337;File=inline=1;width=..;height=..;doNotMoveCursor=1:<base64>\x07`）；整帧文本写完后按绝对坐标发图，一帧可同时放多张图，不会破坏 TUI 布局。其余终端退回 **24 位色象限块**（每个字符格 2×2 像素，比半块字符清晰一倍）。协议探测只读环境变量，不向 stdin 发查询，不会和 Bubble Tea 抢输入。
- **进度跳转**：进度条可用鼠标按住拖动直接跳转，也可用 `←`/`→`（或 `h`/`l`、`[`/`]`）键逐 5 秒快退快进。

## 界面

| 推荐页 | 搜索页 |
| --- | --- |
| ![推荐页](docs/screenshots/discover.png) | ![搜索页](docs/screenshots/search.png) |

| 正在播放 | 歌曲详情 |
| --- | --- |
| ![正在播放](docs/screenshots/nowplaying.png) | ![歌曲详情](docs/screenshots/detail.png) |

![排行榜](docs/screenshots/rank.png)

## 安装

### Windows：Scoop（推荐）

直接安装发布在 GitHub Release 上的清单文件：

```powershell
scoop install https://github.com/pdxrlj/musics/releases/download/v0.0.2/music-tui.json
```

装好后命令是 `music-tui`。`scoop install music-tui` 这种短名只有在清单被放进 Scoop 已添加的 bucket（main / extras 或自定义 bucket）时才可用；直链安装不需要任何前置配置。想用短名，可以自建一个 bucket 并把 `music-tui.json` 放进去，用户先执行一次 `scoop bucket add <名字> <仓库URL>` 即可。

也可以从 [Releases](https://github.com/pdxrlj/musics/releases) 页面直接下载对应平台的二进制。

### 从源码编译

需要 Go 1.27 或更高版本（以 `go.mod` 为准）。

```bash
git clone https://github.com/pdxrlj/musics.git music-tui && cd music-tui
go build -o music-tui ./cmd/music-tui
./music-tui
```

也可以直接 `go install ./cmd/music-tui`。

`ffmpeg` 是可选依赖，只影响 `m4a`/`aac` 等 beep 无法直接解码的格式；没装时这类歌曲会被跳过并给出提示。

## 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--db` | 用户配置目录 | SQLite 文件路径 |
| `--cache-dir` | 用户缓存目录 | 音频缓存目录 |
| `--volume` | 沿用上次 | 初始音量，`0`~`1` |
| `--cover` | `auto` | 是否拉取真实专辑 / 歌单 / 榜单封面图，`off` 完全跳过下载只用字符封面 |
| `--image` | `auto` | 封面图渲染协议：`auto` 自动探测 / `kitty` / `iterm2` / `quadrant` 象限块 / `off` 关闭（也可用环境变量 `MUSIC_TUI_IMAGE`） |
| `--check` | | 只跑接口与数据库自检，不启动界面 |
| `--play` | | 配合 `--check` 验证完整播放链路（会出声） |
| `--version` | | 输出版本号 |

常见用法：

```bash
music-tui                      # 启动
music-tui --image kitty        # 强制使用 Kitty 图形协议（kitty / Ghostty）
music-tui --image iterm2       # 强制使用 iTerm2 内联图协议（WezTerm / iTerm2）
music-tui --image quadrant     # 强制使用 24 位色象限块
music-tui --image off          # 不渲染真实封面图（仍可用字符封面）
music-tui --cover off          # 网络受限时不拉封面
music-tui --volume 0.3         # 初始音量 30%
music-tui --check --play       # 排查取流/解码/声卡问题
```

### 终端要求

- 24 位真彩终端即可正常使用（象限块封面与所有渐变配色都走字符流）。
- 想获得像素级高清封面：启动时会自动探测协议——kitty / Ghostty 走 **Kitty 图形协议**，WezTerm / iTerm2 走 **iTerm2 内联图协议**，也可以 `--image kitty` / `--image iterm2` 强制指定。推荐页歌单卡片、侧边栏正在播放缩略图、排行榜信息头、搜索预览条、歌曲详情与正在播放页的封面都会走高清图。按 `?` 打开帮助可在底部看到当前实际使用的渲染协议。
- **WezTerm 说明**：WezTerm 的 Kitty 图形协议在 Windows ConPTY 下实测不生效（发图后画面是黑块/空白），所以 WezTerm 默认走 iTerm2 内联图协议（`doNotMoveCursor=1` 不移动光标，实测显示正常），无需额外配置。WezTerm 在光标隐藏时会把内联图画到屏幕左下角，程序发图时会临时显示光标、发完立即隐藏；且只有真正写出到终端的帧才提交放置状态，避免 Bubble Tea 合并多帧时漏图。
- tmux / screen 下会自动退回象限块，避免序列被吞。
- 不发送 Sixel（它会推进光标并占用多行，与 Bubble Tea 逐行差量渲染对不上，旧版满屏花屏就是它造成的）；Kitty / iTerm2 序列都不移动光标，整帧文本写完后按绝对坐标发图并用保存/恢复光标包住，整帧行列数保持不变。WezTerm 会把图像绑在单元格上，覆盖到图像的行重绘时会自动补发一次。

## 快捷键

全局：

| 键 | 作用 |
| --- | --- |
| `1`~`5` / `tab` | 切换推荐、搜索、排行、历史、收藏 |
| `←` | 推荐/排行页切到左栏；在左栏再按一次进入侧栏焦点（`j`/`k` 或 `↑`/`↓` 切换页面，`→`/`enter`/`esc` 回到内容） |
| `→` | 推荐/排行页切到右栏；其他页为前进 5 秒 |
| `h` `l` | 后退 / 前进 5 秒 |
| `/` | 聚焦搜索框 |
| `j` `k` / `↑` `↓` | 移动光标 |
| `g` `G` | 跳到首行 / 末行 |
| `enter` | 播放选中歌曲（推荐页：进歌单 / 进歌曲列表） |
| `space` | 暂停 / 继续 |
| `n` `p` | 下一首 / 上一首 |
| `[` `]` | 后退 / 前进 5 秒 |
| `-` `=` | 音量减 / 加 |
| `f` | 收藏 / 取消收藏 |
| `a` | 加入播放队列 |
| `i` | 歌曲详情 |
| `v` | 正在播放页 |
| `s` | 切换音乐源（推荐页切换推荐来源） |
| `r` | 刷新当前页（推荐页重载歌单） |
| `o` `O` | 换排序字段 / 换方向 |
| `e` | 查看最近一次播放失败的原因 |
| `ctrl+l` | 重绘整屏 |
| `?` | 帮助 |
| `q` | 退出 |

推荐页用 `tab` / `←` `→` 在「分类 → 歌单 → 歌曲」三栏间切换焦点，`enter` 逐级进入，`s` 换来源（汽水默认排第一）。左侧导航栏也能用键盘控制：按 `←` 聚焦侧栏后，`j`/`k`（或 `↑`/`↓`、`tab`/`shift+tab`）循环切换页面，`→`/`enter`/`esc` 回到内容区；也可以随时按 `1`~`5` 直接跳页。详情页与正在播放页支持 `j`/`k` 手动滚动歌词，`g` 回到跟随；`←`/`→`（或 `h`/`l`、`[`/`]`）快退 / 快进 5 秒。鼠标可以点侧边栏导航、点侧边栏「正在播放」卡片打开播放页、点排行页页头来源胶囊换平台、点榜单目录选榜、点歌单卡片进歌单、点列表行选中/双击进详情、滚轮翻页、点或拖进度条跳转、点底部播放条控制行切换播放/暂停。

## 数据位置

| 平台 | 数据库 | 缓存 |
| --- | --- | --- |
| Windows | `%APPDATA%\music-tui\library.db` | `%LOCALAPPDATA%\music-tui\audio` |
| macOS | `~/Library/Application Support/music-tui/library.db` | `~/Library/Caches/music-tui/audio` |
| Linux | `~/.config/music-tui/library.db` | `~/.cache/music-tui/audio` |

缓存默认保留 30 个文件，超出后按写入时间淘汰。

## 代码结构

```
cmd/music-tui/    入口：参数、路径、自检
cmd/demo/         只打印搜索结果的命令行小工具
internal/catalog/ 音乐源聚合、搜索重试、取流回退、播放队列、推荐发现（discover.go）
internal/media/   缓存、解码、播放器、实时频谱分析（spectrum.go）
internal/store/   SQLite：历史、收藏、设置
internal/ui/      Bubble Tea 界面：主题（theme.go）、外壳与列表（views.go）、排行榜（rank.go）、
                  推荐页（discover.go）、封面与图像协议（coverart.go / image.go）、播放页与详情、
                  粒子视觉（particles.go）
docs/screenshots/ README 用的界面截图（PNG 成品与对应的 SVG 源文件）
.github/workflows/ci.yml      推送 / PR 时检查格式、测试与编译
.github/workflows/release.yml 推送 v* 标签时发布二进制与 Scoop 清单
```

取流时的分层：`catalog.Search` 负责并发与重试，`catalog.ResolveStream` 负责同源、跨源回退，`media.Player` 只管缓存与音频输出。界面层不直接碰平台接口，所有播放动作都走 `Player`。

## 开发

```bash
go vet ./...
go test ./...
```

界面截图由测试渲染真实帧生成 SVG，再转成 PNG 供 README 使用（`docs/screenshots/*.svg` 是源文件，需要重截时一并提交）：

```powershell
# Windows PowerShell。必须给绝对路径：go test 的工作目录是包目录，
# 写相对路径会把 SVG 落到 internal/ui/docs/screenshots 去。
$env:TUI_SHOT_DIR = "$PWD\docs\screenshots"
go test ./internal/ui -run TestWriteScreenshots -count=1

# SVG 转 PNG：各场景尺寸不同（从 SVG 根元素的 width/height 读取）
# discover/search: 2400x1428，rank/nowplaying: 2400x1512，detail: 2600x1764
rsvg-convert -w 2400 -h 1428 docs\screenshots\discover.svg -o docs\screenshots\discover.png
```

批量重转时可以按 SVG 的 `width`/`height` 自动取尺寸，或用 Edge 截图（每个文件换一个 `--user-data-dir`，否则会命中缓存导致 PNG 不更新）：

```powershell
msedge --headless=new --disable-gpu --hide-scrollbars --window-size=2400,1428 `
  --user-data-dir="$env:TEMP\shot-profile-1" --screenshot=D:\abs\path\search.png file:///D:/abs/path/search.svg
```

## 发布

推送 `v*` 标签（例如 `v0.0.2`）会触发 `.github/workflows/release.yml`：自动编译 `music-tui-linux-amd64`、`music-tui-darwin-arm64`、`music-tui-windows-amd64.exe`，用标签号注入版本，生成带 SHA256 的 `music-tui.json`，并创建 GitHub Release 上传全部资产。当前版本为 **v0.0.2**。

CI 会检查 `gofmt -l`、`go vet`，并在 Linux、macOS、Windows 上跑 `go test ./...` 与编译。

## 说明

- 所有音频、歌词与封面都来自各音乐平台的公开接口，仅供个人学习与本地试听，请支持正版。
- 推荐页的「抖音热歌榜」「汽水推荐歌单」来自 `music-lib` 的汽水发现页接口（分类歌单 + 官方榜单），不是内置的静态歌单，所以会随平台更新；若某个来源暂时拉不到推荐，界面会给出错误提示而不是静默留白。
- 平台改接口或风控收紧时，搜索可能返回空结果，重试与换源通常能绕开；持续失败请开 `--check` 看具体是哪一步。
