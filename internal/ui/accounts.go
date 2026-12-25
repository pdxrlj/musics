package ui

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/guohuiyuan/music-lib/model"
	qrcode "github.com/skip2/go-qrcode"

	"music_demo/internal/catalog"
)

// accountCookiePrefix 是登录 Cookie 在本地 settings 表里的键前缀。
const accountCookiePrefix = "account_cookie_"

// accountPlatformOrder 是账号登录页展示平台的固定顺序。
var accountPlatformOrder = []string{"netease", "qq", "kugou", "bilibili"}

// accountPane 是扫码登录浮层（u 打开）的状态。
type accountPane struct {
	open     bool
	cursor   int    // 平台列表光标
	sourceID string // 非空表示正在看某平台的扫码 / 状态页

	session *model.QRLoginSession // 当前二维码会话（nil 表示尚未生成或已失效）
	qr      []string              // 终端半块字符渲染出的二维码行
	status  model.QRLoginStatus   // 最近一次查询到的状态
	message string                // 状态提示
	loading bool                  // 正在生成二维码
	errText string                // 错误信息

	gen int // 会话代号：取消 / 重开后旧消息一律丢弃
}

// 登录流程消息。
type loginQRMsg struct {
	gen      int
	sourceID string
	session  *model.QRLoginSession
	err      error
}

type loginResultMsg struct {
	gen      int
	sourceID string
	result   *model.QRLoginResult
	err      error
}

// loginPollMsg 由定时器触发，查询一次扫码状态。
type loginPollMsg struct {
	gen      int
	sourceID string
}

// initAccounts 载入本地保存的登录 Cookie 并应用到各平台客户端。
func (a *App) initAccounts() {
	a.accountCookies = map[string]string{}
	if a.store != nil {
		for _, id := range accountPlatformOrder {
			if c := strings.TrimSpace(a.store.Setting(accountCookiePrefix + id)); c != "" {
				a.accountCookies[id] = c
			}
		}
	}
	if a.cat != nil {
		a.cat.ApplyCookies(a.accountCookies)
	}
}

// accountSources 返回支持扫码登录的平台：固定顺序优先，其后是其它已接入登录的来源。
func (a *App) accountSources() []*catalog.Source {
	var out []*catalog.Source
	seen := map[string]bool{}
	for _, id := range accountPlatformOrder {
		for _, src := range a.sources {
			if src != nil && src.ID == id && src.HasLogin() {
				out = append(out, src)
				seen[id] = true
				break
			}
		}
	}
	for _, src := range a.sources {
		if src != nil && src.HasLogin() && !seen[src.ID] {
			out = append(out, src)
			seen[src.ID] = true
		}
	}
	return out
}

// accountSourceByID 按来源 ID 找支持登录的来源。
func (a *App) accountSourceByID(id string) *catalog.Source {
	for _, src := range a.accountSources() {
		if src.ID == id {
			return src
		}
	}
	return nil
}

// accountName 返回来源的展示名，找不到时退回来源 ID。
func (a *App) accountName(id string) string {
	for _, src := range a.sources {
		if src != nil && src.ID == id && src.Name != "" {
			return src.Name
		}
	}
	return id
}

// accountLoggedIn 报告某平台当前是否保存了登录 Cookie。
func (a *App) accountLoggedIn(id string) bool {
	return strings.TrimSpace(a.accountCookies[id]) != ""
}

// resetAccountLoginState 清掉当前扫码会话（保留浮层开关与列表光标）。
func (a *App) resetAccountLoginState() {
	p := &a.accounts
	p.sourceID = ""
	p.session = nil
	p.qr = nil
	p.status = ""
	p.message = ""
	p.loading = false
	p.errText = ""
}

// openAccounts 打开账号登录浮层（u）。
func (a *App) openAccounts() tea.Cmd {
	if a.plFilterFocus {
		a.plFilterFocus = false
		a.plFilterInput.Blur()
	}
	p := &a.accounts
	a.navFocus = false
	p.open = true
	p.gen++
	a.resetAccountLoginState()
	p.cursor = clampInt(p.cursor, 0, maxInt(len(a.accountSources())-1, 0))
	return nil
}

// closeAccounts 关闭账号浮层并作废在途的登录请求 / 轮询。
func (a *App) closeAccounts() {
	p := &a.accounts
	p.open = false
	p.gen++
	a.resetAccountLoginState()
}

// startAccountLogin 为指定平台生成登录二维码。
func (a *App) startAccountLogin(src *catalog.Source) tea.Cmd {
	if src == nil || !src.HasLogin() {
		return nil
	}
	p := &a.accounts
	p.gen++
	gen := p.gen
	p.sourceID = src.ID
	p.session = nil
	p.qr = nil
	p.status = ""
	p.errText = ""
	p.loading = true
	p.message = "正在生成二维码…"
	loginFn := src.LoginFn
	srcID := src.ID
	return func() tea.Msg {
		session, err := loginFn()
		return loginQRMsg{gen: gen, sourceID: srcID, session: session, err: err}
	}
}

// scheduleLoginPoll 安排下一次状态查询。
func (a *App) scheduleLoginPoll(d time.Duration) tea.Cmd {
	gen := a.accounts.gen
	id := a.accounts.sourceID
	return tea.Tick(d, func(time.Time) tea.Msg {
		return loginPollMsg{gen: gen, sourceID: id}
	})
}

// handleAccountsKey 处理账号浮层里的按键。
func (a *App) handleAccountsKey(key string) tea.Cmd {
	p := &a.accounts
	srcs := a.accountSources()
	if p.sourceID != "" {
		// 某平台的扫码 / 状态页
		switch key {
		case "esc":
			p.gen++
			a.resetAccountLoginState()
			return nil
		case "q":
			a.closeAccounts()
			return nil
		case "enter", "r":
			expired := p.status == model.QRLoginStatusExpired || p.status == model.QRLoginStatusFailed
			if !p.loading && (p.session == nil || expired) {
				return a.startAccountLogin(a.accountSourceByID(p.sourceID))
			}
		}
		return nil
	}

	// 平台列表
	switch key {
	case "esc", "q":
		a.closeAccounts()
	case "up", "k":
		p.cursor = clampInt(p.cursor-1, 0, maxInt(len(srcs)-1, 0))
	case "down", "j":
		p.cursor = clampInt(p.cursor+1, 0, maxInt(len(srcs)-1, 0))
	case "enter":
		if len(srcs) == 0 {
			return nil
		}
		p.cursor = clampInt(p.cursor, 0, len(srcs)-1)
		return a.startAccountLogin(srcs[p.cursor])
	case "x":
		if len(srcs) == 0 {
			return nil
		}
		p.cursor = clampInt(p.cursor, 0, len(srcs)-1)
		src := srcs[p.cursor]
		name := a.accountName(src.ID)
		if !a.accountLoggedIn(src.ID) {
			p.message = name + " 尚未登录"
			p.errText = ""
			return nil
		}
		delete(a.accountCookies, src.ID)
		if a.store != nil {
			if err := a.store.SetSetting(accountCookiePrefix+src.ID, ""); err != nil {
				p.message = "退出登录失败：" + err.Error()
				return nil
			}
		}
		if a.cat != nil {
			a.cat.ApplyCookies(a.accountCookies)
		}
		p.errText = ""
		p.message = "已退出" + name + "登录，本地登录态已清除"
		a.setNotice("已退出" + name + "登录")
	}
	return nil
}

// onLoginQR 收到生成的二维码会话：渲染成终端可显示的行并开始轮询状态。
func (a *App) onLoginQR(msg loginQRMsg) tea.Cmd {
	p := &a.accounts
	if !p.open || msg.gen != p.gen || msg.sourceID != p.sourceID {
		return nil
	}
	p.loading = false
	if msg.err != nil || msg.session == nil {
		p.errText = "生成二维码失败"
		if msg.err != nil {
			p.errText += "：" + msg.err.Error()
		}
		p.message = "按 enter 重试 · esc 返回账号列表"
		return nil
	}
	p.session = msg.session
	p.status = ""
	p.errText = ""
	p.message = "请用手机 App 扫码登录"
	rows, err := renderLoginQR(msg.session)
	if err != nil {
		p.session = nil
		p.errText = "生成二维码失败：" + err.Error()
		p.message = "按 enter 重试 · esc 返回账号列表"
		return nil
	}
	p.qr = rows
	return a.scheduleLoginPoll(2 * time.Second)
}

// onLoginPoll 异步查询一次扫码状态。
func (a *App) onLoginPoll(msg loginPollMsg) tea.Cmd {
	p := &a.accounts
	if !p.open || msg.gen != p.gen || msg.sourceID != p.sourceID || p.session == nil || p.loading {
		return nil
	}
	src := a.accountSourceByID(msg.sourceID)
	if src == nil || src.CheckLoginFn == nil {
		p.errText = "当前平台不支持扫码登录"
		p.message = "按 esc 返回账号列表"
		return nil
	}
	key := p.session.Key
	checkFn := src.CheckLoginFn
	gen := msg.gen
	srcID := msg.sourceID
	return func() tea.Msg {
		result, err := checkFn(key)
		return loginResultMsg{gen: gen, sourceID: srcID, result: result, err: err}
	}
}

// onLoginResult 处理扫码状态结果：成功后保存 Cookie 并停止轮询。
func (a *App) onLoginResult(msg loginResultMsg) tea.Cmd {
	p := &a.accounts
	if !p.open || msg.gen != p.gen || msg.sourceID != p.sourceID {
		return nil
	}
	if msg.err != nil || msg.result == nil {
		p.errText = "查询登录状态失败"
		if msg.err != nil {
			p.errText += "：" + msg.err.Error()
		}
		p.message = "网络异常，稍后自动重试…"
		return a.scheduleLoginPoll(2 * time.Second)
	}
	res := msg.result
	p.status = res.Status
	switch res.Status {
	case model.QRLoginStatusSuccess:
		cookie := strings.TrimSpace(res.Cookie)
		if cookie == "" {
			// 防御性兜底：平台只给了 Cookie map 时，排序后拼成标准的 k=v; 形式。
			keys := make([]string, 0, len(res.Cookies))
			for k, v := range res.Cookies {
				if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, k+"="+strings.TrimSpace(res.Cookies[k]))
			}
			if len(parts) > 0 {
				cookie = strings.Join(parts, "; ")
			}
		}
		if cookie == "" {
			p.qr = nil
			p.session = nil
			p.errText = "登录接口没有返回 Cookie"
			p.message = "按 enter 重新生成二维码 · esc 返回账号列表"
			return nil
		}
		if a.accountCookies == nil {
			a.accountCookies = map[string]string{}
		}
		a.accountCookies[p.sourceID] = cookie
		p.qr = nil
		p.errText = ""
		if a.store != nil {
			if err := a.store.SetSetting(accountCookiePrefix+p.sourceID, cookie); err != nil {
				p.errText = "登录成功，但保存登录态失败：" + err.Error()
				p.message = "本次运行内仍可使用；下次启动需重新登录"
			} else {
				p.message = "登录成功，登录态已保存，下次启动自动生效"
			}
		} else {
			p.message = "登录成功（未找到本地存储，下次启动需重新登录）"
		}
		a.setNotice(a.accountName(p.sourceID) + " 登录成功")
		return nil
	case model.QRLoginStatusScanned:
		p.message = "已扫码，请在手机上确认登录"
		p.errText = ""
		return a.scheduleLoginPoll(2 * time.Second)
	case model.QRLoginStatusWaiting:
		p.message = "等待扫码…"
		p.errText = ""
		return a.scheduleLoginPoll(2 * time.Second)
	case model.QRLoginStatusExpired:
		p.qr = nil
		p.errText = ""
		p.message = "二维码已过期，按 enter 重新生成 · esc 返回账号列表"
		return nil
	case model.QRLoginStatusFailed:
		p.qr = nil
		p.errText = res.Message
		if p.errText == "" {
			p.errText = "平台拒绝了本次登录"
		}
		p.message = "按 enter 重新生成二维码 · esc 返回账号列表"
		return nil
	default:
		if res.Message != "" {
			p.message = res.Message
		}
		return a.scheduleLoginPoll(2 * time.Second)
	}
}

// viewAccounts 渲染账号登录浮层：平台列表或某平台的扫码页。
func (a *App) viewAccounts(w, h int) string {
	if a.accounts.sourceID != "" {
		return a.viewAccountQR(w, h)
	}
	srcs := a.accountSources()
	if len(srcs) == 0 {
		box := overlayBox(styleAccent, []string{"账号登录", "", "当前没有支持扫码登录的平台", "", "esc 返回"}, w, h)
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
	}
	p := &a.accounts
	boxW := clampInt(w*50/100, 40, 60)
	if boxW > w-4 {
		boxW = maxInt(w-4, 16)
	}
	contentW := maxInt(boxW-6, 10)
	lines := []string{styleSectionTitle.Render(truncate("账号登录 · 扫码", contentW)), ""}
	nameW := 0
	for _, src := range srcs {
		if tw := textWidth(src.Name); tw > nameW {
			nameW = tw
		}
	}
	cursor := clampInt(p.cursor, 0, len(srcs)-1)
	for i, src := range srcs {
		state := "未登录"
		logged := a.accountLoggedIn(src.ID)
		if logged {
			state = "已登录"
		}
		row := padRight(src.Name, nameW) + "   " + state
		if i == cursor {
			lines = append(lines, styleSelected.Render(" "+padRight(truncate("› "+row, contentW-2), contentW-2)+" "))
			continue
		}
		style := styleMuted
		if logged {
			style = styleNotice
		}
		lines = append(lines, style.Render("  "+truncate(row, contentW-2)))
	}
	lines = append(lines, "", styleFaint.Render(truncate("登录态保存在本地，下次启动自动生效；x 退出当前平台登录", contentW)))
	if p.message != "" {
		lines = append(lines, styleText.Render(truncate(p.message, contentW)))
	}
	box := styleHelpBox.Width(contentW + 6).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

// viewAccountQR 渲染某平台的扫码页；终端高度放不下二维码时给出链接与放大提示。
func (a *App) viewAccountQR(w, h int) string {
	p := &a.accounts
	src := a.accountSourceByID(p.sourceID)
	name := p.sourceID
	if src != nil && src.Name != "" {
		name = src.Name
	}
	state := "未登录"
	if a.accountLoggedIn(p.sourceID) {
		state = "已登录"
	}
	maxContentW := maxInt(w-6, 10)
	title := truncate(name+" · 扫码登录（"+state+"）", maxContentW)
	msg := p.message
	if msg == "" {
		msg = "请用手机 App 扫码登录"
	}
	hint := truncate("esc 取消并返回账号列表 · q 关闭", maxContentW)
	success := p.status == model.QRLoginStatusSuccess
	expired := p.status == model.QRLoginStatusExpired || p.status == model.QRLoginStatusFailed
	showQR := p.session != nil && len(p.qr) > 0 && !success && !expired
	if showQR {
		// 边框 / 内边距 4 行 + 标题 + 空行 + 空行 + 状态（可能带错误）+ 提示
		need := len(p.qr) + 9
		if p.errText != "" {
			need++
		}
		if need > h || textWidth(p.qr[0])+6 > w {
			showQR = false
		}
	}

	lines := []string{styleSectionTitle.Render(title), ""}
	contentW := textWidth(title)
	note := func(s string) {
		if tw := textWidth(s); tw > contentW {
			contentW = tw
		}
	}
	if showQR {
		lines = append(lines, p.qr...)
		contentW = maxInt(contentW, textWidth(p.qr[0]))
		lines = append(lines, "")
	} else {
		if !p.loading && p.session != nil && (p.session.URL != "" || p.session.ImageURL != "") && !success && !expired {
			tip := "当前窗口太小，放大窗口后可显示二维码。"
			if strings.TrimSpace(p.session.URL) != "" {
				tip = "当前窗口太小，放大窗口后可显示二维码；也可以复制以下链接："
			}
			tip = truncate(tip, maxContentW)
			note(tip)
			lines = append(lines, styleFaint.Render(tip))
			urlW := maxInt(minInt(w-12, maxContentW), 10)
			for _, l := range wrapText(p.session.URL, urlW, 4) {
				note(l)
				lines = append(lines, styleText.Render(l))
			}
			lines = append(lines, "")
		}
	}
	if p.errText != "" {
		for _, l := range wrapText(p.errText, maxContentW, 2) {
			note(l)
			lines = append(lines, styleError.Render(l))
		}
	}
	msgStyle := styleText
	switch {
	case success:
		msgStyle = styleNotice
	case expired:
		msgStyle = stylePink
	case len(p.qr) > 0 && showQR:
		msgStyle = styleAccent
	}
	msg = truncate(msg, maxContentW)
	note(msg)
	lines = append(lines, msgStyle.Render(msg))
	note(hint)
	lines = append(lines, styleFaint.Render(hint))

	box := styleHelpBox.Width(contentW + 6).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

// renderLoginQR 根据登录会话生成可直接扫的终端二维码：
// 有登录 URL 的平台自行编码；QQ 音乐只返回二维码 PNG（data URI），就从图片像素还原模块。
func renderLoginQR(session *model.QRLoginSession) ([]string, error) {
	if session == nil {
		return nil, fmt.Errorf("登录会话为空")
	}
	if u := strings.TrimSpace(session.URL); u != "" {
		return renderTerminalQR(u)
	}
	if img := strings.TrimSpace(session.ImageURL); img != "" {
		return renderQRImage(img)
	}
	return nil, fmt.Errorf("平台没有返回二维码内容")
}

// renderTerminalQR 把文本编码成二维码并渲染成终端半块字符。
func renderTerminalQR(content string) ([]string, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("二维码内容为空")
	}
	q, err := qrcode.New(content, qrcode.Low)
	if err != nil {
		return nil, err
	}
	q.DisableBorder = true
	return renderQRMatrix(q.Bitmap(), 2)
}

// renderQRImage 解析二维码图片（data:image/png;base64,… 或裸 PNG）并渲染成终端半块字符。
func renderQRImage(dataURI string) ([]string, error) {
	payload := strings.TrimSpace(dataURI)
	if strings.HasPrefix(payload, "data:") {
		comma := strings.Index(payload, ",")
		if comma < 0 {
			return nil, fmt.Errorf("二维码图片 data URI 无效")
		}
		meta := payload[:comma]
		payload = payload[comma+1:]
		if strings.Contains(meta, ";base64") {
			raw, err := base64.StdEncoding.DecodeString(payload)
			if err != nil {
				return nil, fmt.Errorf("解码二维码图片失败：%w", err)
			}
			payload = string(raw)
		}
	}
	img, err := png.Decode(strings.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("解析二维码图片失败：%w", err)
	}
	bits, err := qrModulesFromImage(img)
	if err != nil {
		return nil, err
	}
	return renderQRMatrix(bits, 2)
}

// qrModulesFromImage 从干净的黑白二维码图片里识别模块网格并采样成布尔矩阵。
// 通过左上角定位图案（7 个模块宽）推算模块边长，兼容不同的模块像素尺寸。
func qrModulesFromImage(img image.Image) ([][]bool, error) {
	b := img.Bounds()
	darkAt := func(x, y int) bool {
		r, g, bl, a := img.At(x, y).RGBA()
		if a < 0x8000 {
			return false
		}
		// 以人眼亮度加权判断深色模块。
		return (299*r+587*g+114*bl)/1000 < 0x8000
	}
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !darkAt(x, y) {
				continue
			}
			if x < minX {
				minX = x
			}
			if y < minY {
				minY = y
			}
			if x > maxX {
				maxX = x
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if maxX < 0 {
		return nil, fmt.Errorf("二维码图片中没有深色模块")
	}
	w, h := maxX-minX+1, maxY-minY+1
	validN := func(n int) bool { return n >= 21 && n <= 177 && n%4 == 1 }
	mod, n := 0, 0
	// 左上角定位图案第一行最左侧的深色连续段正好是 7 个模块。
	run := 0
	for x := minX; x <= maxX && darkAt(x, minY); x++ {
		run++
	}
	if run > 0 && run%7 == 0 {
		if m := run / 7; m > 0 && w%m == 0 && h%m == 0 && w/m == h/m && validN(w/m) {
			mod, n = m, w/m
		}
	}
	if n == 0 {
		for cand := 21; cand <= 177; cand += 4 {
			if w%cand == 0 && h%cand == 0 && w/cand == h/cand {
				n, mod = cand, w/cand
				break
			}
		}
	}
	if n == 0 {
		return nil, fmt.Errorf("无法识别二维码模块网格（%d×%d 像素）", w, h)
	}
	bits := make([][]bool, n)
	for r := 0; r < n; r++ {
		row := make([]bool, n)
		for c := 0; c < n; c++ {
			row[c] = darkAt(minX+c*mod+mod/2, minY+r*mod+mod/2)
		}
		bits[r] = row
	}
	return bits, nil
}

// renderQRMatrix 把二维码模块矩阵渲染成终端半块字符：每个字符单元 1 列宽 × 2 个模块高，
// 用「▀ ▄ █ 空格」配合黑字白底真彩色拼出黑白模块，四周附带 quiet 个模块宽的白色静区。
func renderQRMatrix(bits [][]bool, quiet int) ([]string, error) {
	n := len(bits)
	if n == 0 {
		return nil, fmt.Errorf("二维码矩阵为空")
	}
	for _, row := range bits {
		if len(row) != n {
			return nil, fmt.Errorf("二维码矩阵不是正方形")
		}
	}
	size := n + quiet*2
	dark := func(y, x int) bool {
		yy, xx := y-quiet, x-quiet
		if yy < 0 || yy >= n || xx < 0 || xx >= n {
			return false
		}
		return bits[yy][xx]
	}
	const prefix = "\x1b[38;2;0;0;0m\x1b[48;2;255;255;255m"
	const reset = "\x1b[0m"
	rows := (size + 1) / 2
	out := make([]string, 0, rows)
	for r := 0; r < rows; r++ {
		top := r * 2
		bottom := top + 1
		var sb strings.Builder
		sb.Grow(len(prefix) + size*3 + len(reset))
		sb.WriteString(prefix)
		for c := 0; c < size; c++ {
			t := dark(top, c)
			b := bottom < size && dark(bottom, c)
			switch {
			case t && b:
				sb.WriteString("█")
			case t && !b:
				sb.WriteString("▀")
			case !t && b:
				sb.WriteString("▄")
			default:
				sb.WriteString(" ")
			}
		}
		sb.WriteString(reset)
		out = append(out, sb.String())
	}
	return out, nil
}
