# music-tui

[![CI](../../actions/workflows/ci.yml/badge.svg)](../../actions/workflows/ci.yml)

在终端里搜歌、听歌的播放器。七个音乐平台的搜索结果聚在一屏，播放队列、歌词滚动、播放历史与收藏都在同一个界面里完成。

![搜索页](docs/screenshots/search.png)

## 功能

- **多源聚合搜索**：酷狗、网易云、QQ、酷我、咪咕、汽水、哔哩哔哩并发检索，结果按来源轮次交错排列，第一屏就能看到各平台的可选项。
- **取流回退**：某个 hash 被标成付费资源时，先在同源里找可播版本，再跨源找同名同曲，界面会提示实际播的是哪个版本。
- **播放与缓存**：音频下载到本地缓存后再播放，因此有精确时长、进度拖动和 seek；`m4a`/`aac` 会先转成 `flac`（需要 `ffmpeg`）。
- **排行榜**：酷狗榜单目录 + 榜单歌曲，左栏切榜单，右栏选歌。
- **歌词**：解析 LRC 时间轴，逐句跟随高亮，可手动上下翻动。
- **历史与收藏**：SQLite 落盘，重启后仍在。
- **视觉**：「正在播放」与「歌曲详情」两页均用纯字符层粒子视觉——旋转色相的粒子圆盘、环绕轨道粒子、上升音符与频谱律动条，全部画在字符流里，不依赖终端图形协议（也就不会因位图补画错位而花屏）；播放时随帧动画、暂停即定格。
- **进度跳转**：进度条可用鼠标按住拖动直接跳转，也可用 `←`/`→`（或 `h`/`l`、`[`/`]`）键逐 5 秒快退快进。

## 界面

| 正在播放 | 歌曲详情 |
| --- | --- |
| ![正在播放](docs/screenshots/nowplaying.png) | ![歌曲详情](docs/screenshots/detail.png) |

![排行榜](docs/screenshots/rank.png)

## 安装

需要 Go 1.27 或更高版本（以 `go.mod` 为准）。

```bash
git clone <repo> music-tui && cd music-tui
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
| `--cover` | `auto` | （遗留）是否拉取专辑封面图；当前播放页与详情页已改用粒子视觉、不再展示封面图，`off` 可完全跳过下载 |
| `--check` | | 只跑接口与数据库自检，不启动界面 |
| `--play` | | 配合 `--check` 验证完整播放链路（会出声） |
| `--version` | | 输出版本号 |

常见用法：

```bash
music-tui                      # 启动
music-tui --cover off          # 网络受限时不拉封面
music-tui --volume 0.3         # 初始音量 30%
music-tui --check --play       # 排查取流/解码/声卡问题
```

### 终端要求

界面全部用字符渲染（半块真彩字符 + 彩色粒子字符），不向终端发送任何位图或图形协议，只需终端支持 24 位真彩即可。以前的满屏花屏来自旧 Sixel 位图在整帧之外补画错位，现已彻底移除。专辑封面图也不再在播放页/详情页展示（`--cover` 为遗留选项）。

## 快捷键

全局：

| 键 | 作用 |
| --- | --- |
| `1`~`4` / `tab` | 切换搜索、排行、历史、收藏 |
| `/` | 聚焦搜索框 |
| `j` `k` / `↑` `↓` | 移动光标 |
| `g` `G` | 跳到首行 / 末行 |
| `enter` | 播放选中歌曲 |
| `space` | 暂停 / 继续 |
| `n` `p` | 下一首 / 上一首 |
| `[` `]` / `←` `→` | 后退 / 前进 5 秒（排行榜页 `←` `→` 切左/右栏） |
| `-` `=` | 音量减 / 加 |
| `f` | 收藏 / 取消收藏 |
| `a` | 加入播放队列 |
| `i` | 歌曲详情 |
| `v` | 正在播放页 |
| `s` | 切换音乐源 |
| `o` `O` | 换排序字段 / 换方向 |
| `e` | 查看最近一次播放失败的原因 |
| `ctrl+l` | 重绘整屏 |
| `?` | 帮助 |
| `q` | 退出 |

详情页与正在播放页支持 `j`/`k` 手动滚动歌词，`g` 回到跟随；`←`/`→`（或 `h`/`l`、`[`/`]`）快退 / 快进 5 秒。鼠标可以点标签、点列表行、滚轮翻页、点或拖进度条跳转。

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
internal/catalog/ 音乐源聚合、搜索重试、取流回退、播放队列
internal/media/   缓存、解码、播放器
internal/store/   SQLite：历史、收藏、设置
internal/ui/      Bubble Tea 界面：布局、列表、歌词、封面、粒子视觉
docs/screenshots/ README 用的界面截图
```

取流时的分层：`catalog.Search` 负责并发与重试，`catalog.ResolveStream` 负责同源、跨源回退，`media.Player` 只管缓存与音频输出。界面层不直接碰平台接口，所有播放动作都走 `Player`。

## 开发

```bash
go vet ./...
go test ./...
```

界面截图由测试渲染真实帧生成 SVG，再转成 PNG 供 README 使用（`docs/screenshots/*.svg` 是源文件，需要重截时一并提交）：

```bash
# Windows PowerShell。注意必须给绝对路径：go test 的工作目录是包目录，
# 写相对路径会把 SVG 落到 internal/ui/docs/screenshots 去。
$env:TUI_SHOT_DIR = "$PWD\docs\screenshots"
go test ./internal/ui -run TestWriteScreenshots

# 转 PNG，两者都要绝对路径
rsvg-convert -w 2400 -h 1428 search.svg -o D:\abs\path\search.png
msedge --headless=new --disable-gpu --hide-scrollbars --window-size=2400,1428 `
  --user-data-dir=$env:TEMP\shot-profile --screenshot=D:\abs\path\search.png file:///D:/abs/path/search.svg
```

`--window-size` 取 SVG 根元素的 `width`/`height`。Edge 复用同一个 `--user-data-dir` 会命中缓存导致 PNG 不更新，批量重转时每个文件换一个 profile 目录。

CI 会检查 `gofmt -l`、`go vet`，并在 Linux、macOS、Windows 上跑 `go test ./...` 与编译。

## 说明

- 所有音频、歌词与封面都来自各音乐平台的公开接口，仅供个人学习与本地试听，请支持正版。
- 平台改接口或风控收紧时，搜索可能返回空结果，重试与换源通常能绕开；持续失败请开 `--check` 看具体是哪一步。
