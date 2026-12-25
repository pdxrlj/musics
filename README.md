# music-tui

[![CI](https://github.com/pdxrlj/musics/actions/workflows/ci.yml/badge.svg)](https://github.com/pdxrlj/musics/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pdxrlj/musics)](https://github.com/pdxrlj/musics/releases)

在终端里搜歌、听歌的播放器。七个音乐平台的搜索结果聚在一屏，打开就有推荐歌单可逛（含汽水音乐的抖音热歌榜与推荐歌单），播放队列、歌词滚动、播放历史与收藏都在同一个界面里完成。

![推荐页](docs/screenshots/discover.png)

## 功能

- **推荐发现**：按来源浏览分类歌单，左栏分组分类、中栏歌单卡片（带高清封面缩略图，每张卡片是四周淡色实线包住的圆角胶囊，上下胶囊边框紧邻、中间不再插空白行）、右栏歌曲三栏联动。汽水音乐（抖音生态）额外提供「抖音热歌榜」与「汽水推荐歌单」两个入口，加上每日推荐、流行、华语等 13 个分类；酷狗、网易云、QQ、酷我同样支持分类歌单。咪咕与哔哩哔哩暂无推荐接口，不会进入“推荐来源”的可用列表，但仍会以「无推荐 / 仅搜索」的说明项出现在来源浮层里。
- **歌单过滤与收藏置顶**：推荐页歌单栏按 `/` 输入关键词即时过滤（歌单名 / 作者 / 简介，空格分词全部命中，忽略大小写）；按 `f` 收藏并置顶当前歌单，收藏的歌单跨分类、跨来源固定显示在最前（★ 标记，最近收藏在前），再按 `f` 取消。收藏歌单保存在本地 SQLite，重启后仍置顶。
- **扫码登录**：`MUSIC TUI` 品牌标题右侧有一枚淡色的「u 登录」小提示（窄屏时紧跟在品牌后面），可直接点击或按 `u`；不再在导航下方占一整行按钮。账号浮层支持**网易云音乐、QQ 音乐、酷狗音乐、哔哩哔哩**四个平台扫码登录，终端直接显示可扫的二维码（QQ 音乐返回的二维码图片会还原成终端模块）。登录成功后 Cookie 保存在本地，后续搜索、取流自动带登录态；在浮层按 `x` 可退出该平台登录。酷我、咪咕、汽水未接入扫码登录。
- **多源聚合搜索**：酷狗、网易云、QQ、酷我、咪咕、汽水、哔哩哔哩并发检索，结果按来源轮次交错排列，第一屏就能看到各平台的可选项。来源浮层在搜索页列出「全部来源」+ 全部 7 个平台；在推荐 / 排行页也保留全部平台，当前页不支持的平台会后置并标注「无推荐」「无榜单」或「仅搜索」，选中确认后会自动切到搜索页并选定该来源（例如哔哩哔哩就在搜索页使用）。浮层以当前项为中心滚动，底部显示 `当前位置/总数`。
- **取流回退**：某个 hash 被标成付费资源时，先在同源里找可播版本，再跨源找同名同曲（含哔哩哔哩这类标题带噪声、时长有偏差的视频源，自动排除鼓谱/教学/其它版本），界面会提示实际播的是哪个版本。
- **播放与缓存**：默认流式播放（边下载边解码出声），同时顺序写入缓存文件，完整播完后落盘为正式缓存；再次播放优先命中本地缓存，支持精确时长、进度拖动与 seek。`m4a`/`aac` 等需要 ffmpeg 转码的格式会自动回退到完整下载缓存后播放（需要安装 `ffmpeg`）。设置页可切换「流式播放 / 缓存优先」；缓存优先模式下播放中会自动预取队列下一首，一首播完自动接播列表里的下一首，播放途中进入新歌单或榜单时也会跟随该列表续播。
- **排行榜**：榜单目录按平台分组（热门 / 特色榜 / 主题榜 / 曲风榜 / 地区榜…），右栏榜单信息头展示封面、更新频率、曲目数与简介；页头一排来源胶囊点击即换平台，左栏选榜、右栏选歌。
- **歌词**：解析 LRC 时间轴，逐句跟随高亮，可手动上下翻动。
- **历史与收藏**：SQLite 落盘，重启后仍在。
- **设置页**：按 `6` 进入，`↑`/`↓`（或 `k`/`j`）选择三个设置项，光标所在整行高亮；播放模式用一行 `● 流式播放　○ 缓存优先` 表示，`←`/`→` 或 `enter` 切换。清空缓存是危险操作：`enter` 第一次只在行内显示红色确认态（再按 `enter` 或 `y` 才执行，`esc`/`n` 或移动光标取消），`c`/`C` 只负责定位并进入确认态，不再立即删除；空格始终留给全局播放 / 暂停，`r` 刷新缓存统计。
- **视觉**：深空蓝紫底色 + 极光渐变（紫罗兰 → 玫红 → 青），左侧固定导航栏（含 NOW PLAYING 卡片）、嵌标题圆角面板、键帽提示、来源彩色标记、金/银/铜奖牌序号、整宽渐变进度线 + 控制条的底部播放条。`正在播放` / `歌曲详情` 有真实封面时按终端能力画高清封面（外圈带从封面取色的渐变边框），没有封面时退回纯字符粒子视觉（旋转色相的粒子圆盘、环绕轨道粒子、上升音符与频谱律动条）。播放页的频谱来自真实音频 PCM 的 2048 点 FFT（32 段对数频带、快起慢落包络平滑），按频率沿青 → 紫 → 玫红渐变着色。
- **高清封面（终端图形协议）**：基于 Bubble Tea v2 原生 `View.Images` 绘制封面——**kitty / Ghostty** 走 Kitty 图形协议，**iTerm2 / WezTerm** 走 iTerm2 内联图协议（Windows WezTerm 经 ConPTY 时由专用输出通道在发图前临时显示光标，避免定位被吞），**Windows Terminal（1.22 及以上，PowerShell 的默认宿主）** 走 **Sixel** 图形协议；**tmux/screen 及不支持图形协议的终端**自动使用 **24 位色象限块**（每个字符格 2×2 像素，比半块字符清晰一倍）。协议探测只读环境变量，不向 stdin 发查询，不会和 Bubble Tea 抢输入。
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
scoop install https://github.com/pdxrlj/musics/releases/download/v0.0.4/music-tui.json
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
| `--image` | `auto` | 封面图渲染协议：`auto` 自动探测 / `kitty` / `iterm2` / `sixel` / `quadrant` 象限块 / `off` 关闭（也可用环境变量 `MUSIC_TUI_IMAGE`） |
| `--check` | | 只跑接口与数据库自检，不启动界面 |
| `--play` | | 配合 `--check` 验证完整播放链路（会出声） |
| `--version` | | 输出版本号 |

常见用法：

```bash
music-tui                      # 启动
music-tui --image kitty        # 强制使用 Kitty 图形协议（kitty / Ghostty）
music-tui --image iterm2       # 强制使用 iTerm2 内联图协议（WezTerm / iTerm2）
music-tui --image sixel        # 强制使用 Sixel 图形协议（Windows Terminal / foot / xterm 等）
music-tui --image quadrant     # 强制使用 24 位色象限块
music-tui --image off          # 不渲染真实封面图（仍可用字符封面）
music-tui --cover off          # 网络受限时不拉封面
music-tui --volume 0.3         # 初始音量 30%
music-tui --check --play       # 排查取流/解码/声卡问题
```

### 终端要求

- 24 位真彩终端即可正常使用（象限块封面与所有渐变配色都走字符流）。
- 想获得像素级高清封面：启动时会自动探测协议——kitty / Ghostty 走 **Kitty 图形协议**，iTerm2 / WezTerm 走 **iTerm2 内联图协议**，**Windows Terminal 1.22 及以上** 走 **Sixel 图形协议**；也可以 `--image kitty` / `--image iterm2` / `--image sixel` / `--image quadrant` 强制指定。推荐页歌单卡片、侧边栏正在播放缩略图、排行榜信息头、搜索预览条、歌曲详情与正在播放页的封面都会按当前协议渲染。按 `?` 打开帮助可在底部看到当前实际使用的渲染协议。
- **PowerShell 用户**：能不能高清取决于承载 PowerShell 的终端，而不是 PowerShell 版本。Windows 11 默认的 **Windows Terminal**（`wt.exe`，1.22 起支持 Sixel）里直接运行 `music-tui` 就会自动走 Sixel，Windows PowerShell 5.1 与 PowerShell 7 都可以；如果窗口是旧式控制台（conhost）或 VS Code 集成终端（图像支持默认关闭，可在设置里打开 `terminal.integrated.enableImages`），会退回象限块——请改用 Windows Terminal 打开 PowerShell 再运行。用 `(Get-AppxPackage Microsoft.WindowsTerminal).Version` 可查 Windows Terminal 版本。也可以先 `music-tui --image sixel` 强制验证：能正常显示就说明终端支持 Sixel，只是自动探测没命中。
- **WezTerm 说明**：Windows WezTerm 经 ConPTY 转发时，光标隐藏（DECTCEM 关闭）期间 iTerm2 内联图的光标定位会被 ConPTY 丢掉，导致图片错位；同时 Kitty 的 APC 序列会被吞掉。因此 WezTerm 下会自动走 iTerm2 协议，并在每帧文本写完后通过专用输出通道显示光标、按绝对坐标发图再隐藏光标，即可正常显示高清封面。tmux / screen 下仍自动退回象限块。
- **Sixel 说明**：Sixel 的保存/恢复光标、按坐标重绘和避免屏幕末行滚屏都由 Bubble Tea v2 的 `View.Images` 渲染器负责（`image_render.go` 的 overlay 路径），和 Kitty / iTerm2 一样不再手写发图序列。自动探测通过 `WT_SESSION` 环境变量识别 Windows Terminal；更老的 Windows Terminal（低于 1.22）会忽略 Sixel 序列，请升级终端，或用 `--image quadrant` 强制象限块。

## 快捷键

全局：

| 键 | 作用 |
| --- | --- |
| `1`~`6` / `tab` | 切换推荐、搜索、排行、历史、收藏、设置 |
| `←` | 推荐/排行页切到左栏；在左栏再按一次进入侧栏焦点（`j`/`k` 或 `↑`/`↓` 切换页面，`→`/`enter`/`esc` 回到内容） |
| `→` | 推荐/排行页切到右栏；其他页为前进 5 秒 |
| `h` `l` | 后退 / 前进 5 秒 |
| `/` | 聚焦搜索框；推荐页歌单栏聚焦时改为过滤歌单（输入歌单名 / 作者关键词） |
| `j` `k` / `↑` `↓` | 移动光标 |
| `g` `G` | 跳到首行 / 末行 |
| `enter` | 播放选中歌曲（推荐页：进歌单 / 进歌曲列表） |
| `space` | 暂停 / 继续 |
| `n` `p` | 下一首 / 上一首 |
| `[` `]` | 后退 / 前进 5 秒 |
| `-` `=` | 音量减 / 加 |
| `f` | 收藏 / 取消收藏歌曲；推荐页歌单栏聚焦时收藏并置顶 / 取消收藏歌单 |
| `a` | 加入播放队列 |
| `i` | 歌曲详情 |
| `v` | 正在播放页 |
| `u` | 账号登录（网易云 / QQ / 酷狗 / 哔哩哔哩扫码登录）；登录页内 `enter` 扫码 / 重试，`x` 退出当前平台，`esc` 返回或取消 |
| `s` | 切换音乐源（推荐页切换推荐来源） |
| `r` | 刷新当前页（推荐页重载歌单） |
| `o` `O` | 换排序字段 / 换方向 |
| `e` | 查看最近一次播放失败的原因 |
| `ctrl+l` | 重绘整屏 |
| `?` | 帮助 |
| `q` | 退出 |

推荐页用 `tab` / `←` `→` 在「分类 → 歌单 → 歌曲」三栏间切换焦点，`enter` 逐级进入，`s` 换来源（汽水默认排第一）。焦点在歌单栏时：按 `/` 进入过滤输入，输入即过滤，`↑`/`↓` 在结果里选歌单，`enter` 看选中歌单的歌曲，`esc` 清空过滤并退出输入（过滤词还在时，标题会显示「筛选:关键词 条数」）；按 `f` 收藏并置顶选中歌单。收藏置顶优先于当前分类，因此切换分类或来源后仍然排在最前；同 ID 不同来源的歌单互不影响。登录浮层里 `↑`/`↓` 选择平台，`enter` 生成二维码并开始轮询扫码状态，二维码过期按 `enter` 重新生成；如果终端高度不够，会提示放大窗口并给出可复制的登录链接。左侧导航栏也能用键盘控制：按 `←` 聚焦侧栏后，`j`/`k`（或 `↑`/`↓`、`tab`/`shift+tab`）循环切换页面，`→`/`enter`/`esc` 回到内容区；也可以随时按 `1`~`6` 直接跳页。详情页与正在播放页支持 `j`/`k` 手动滚动歌词，`g` 回到跟随；`←`/`→`（或 `h`/`l`、`[`/`]`）快退 / 快进 5 秒。鼠标可以点侧边栏导航、点侧边栏「正在播放」卡片打开播放页、点排行页页头来源胶囊换平台、点榜单目录选榜、点歌单卡片进歌单、点列表行选中/双击进详情、滚轮翻页、点或拖进度条跳转、点底部播放条控制行切换播放/暂停。

来源浮层里带「无推荐 / 无榜单 / 仅搜索」的平台不是不可用：在这类项上按 `enter` 会跳到搜索页并把搜索来源设为该平台，所以哔哩哔哩在推荐 / 排行页的来源浮层里也能看到并选到。登录入口是 `MUSIC TUI` 标题右侧的淡色「u 登录」小字，可以直接点击。设置页中 `↑`/`↓`（或 `j`/`k`）选择项目，`←`/`→` 只在播放模式项上切换，`enter` 第一次进入清空确认、再次 `enter` 或 `y` 才执行，`esc`/`n` 或移动选择取消；`c`/`C` 只定位并进入确认态，空格始终是播放 / 暂停。

## 数据位置

| 平台 | 数据库 | 缓存 |
| --- | --- | --- |
| Windows | `%APPDATA%\music-tui\library.db` | `%LOCALAPPDATA%\music-tui\audio` |
| macOS | `~/Library/Application Support/music-tui/library.db` | `~/Library/Caches/music-tui/audio` |
| Linux | `~/.config/music-tui/library.db` | `~/.cache/music-tui/audio` |

缓存默认保留 30 个文件，超出后按写入时间淘汰。

歌单收藏与平台登录态也保存在同一个 SQLite 数据库：收藏歌单在 `playlist_favorites` 表，登录 Cookie 在 `settings` 表的 `account_cookie_<平台>` 键下（明文保存，仅用于本机请求各平台接口；请勿把数据库文件分享给他人）。

## 代码结构

```
cmd/music-tui/    入口：参数、路径、自检
cmd/demo/         只打印搜索结果的命令行小工具
internal/catalog/ 音乐源聚合、搜索重试、取流回退、播放队列、推荐发现（discover.go）
internal/media/   缓存、解码、播放器、实时频谱分析（spectrum.go）
internal/store/   SQLite：历史、收藏、歌单收藏（playlist.go）、设置
internal/ui/      Bubble Tea 界面：主题（theme.go）、外壳与列表（views.go）、排行榜（rank.go）、
                  推荐页（discover.go）、封面与图像协议（coverart.go / image.go）、播放页与详情、
                  粒子视觉（particles.go）
docs/screenshots/ README 界面截图
.github/workflows/ci.yml      推送 / PR 时检查格式、测试与编译
.github/workflows/release.yml 推送 v* 标签时发布二进制与 Scoop 清单
```

取流时的分层：`catalog.Search` 负责并发与重试，`catalog.ResolveStream` 负责同源、跨源回退，`media.Player` 只管缓存与音频输出。界面层不直接碰平台接口，所有播放动作都走 `Player`。

## 说明

- 所有音频、歌词与封面都来自各音乐平台的公开接口，仅供个人学习与本地试听，请支持正版。
- 扫码登录只是把手机 App 授权后的 Cookie 存在本机，供各平台接口使用；登录态可能过期，过期后用 `u` 重新扫码即可。如果某个平台调整了接口，对应登录或会员内容可能暂时不可用。
- 平台改接口或风控收紧时，搜索可能返回空结果，重试与换源通常能绕开；持续失败请开 `--check` 看具体是哪一步。
