package ui

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/guohuiyuan/music-lib/model"
	qrcode "github.com/skip2/go-qrcode"

	"music_demo/internal/catalog"
	"music_demo/internal/media"
)

func TestRenderTerminalQR(t *testing.T) {
	rows, err := renderTerminalQR("https://music.163.com/login?codekey=test-key")
	if err != nil {
		t.Fatalf("渲染二维码失败: %v", err)
	}
	if len(rows) < 10 {
		t.Fatalf("二维码行数过少: %d", len(rows))
	}
	width := -1
	halfBlocks := 0
	for i, row := range rows {
		if !strings.HasPrefix(row, "\x1b[38;2;0;0;0m\x1b[48;2;255;255;255m") {
			t.Fatalf("第 %d 行缺少黑字白底前缀", i)
		}
		if !strings.HasSuffix(row, "\x1b[0m") {
			t.Fatalf("第 %d 行缺少重置序列", i)
		}
		plain := ansi.Strip(row)
		if w := textWidth(plain); width == -1 {
			width = w
		} else if w != width {
			t.Fatalf("二维码各行宽度应一致：第 %d 行 %d，期望 %d", i, w, width)
		}
		if strings.ContainsAny(plain, "▀▄█") {
			halfBlocks++
		}
		// 四周有 2 个模块的静区：首尾两列、首末两行应为白色（空格）。
		if plain[0] != ' ' || plain[len(plain)-1] != ' ' {
			t.Fatalf("第 %d 行左右缺少白色静区: %q", i, plain)
		}
	}
	if width < 25 {
		t.Fatalf("二维码宽度异常: %d", width)
	}
	if halfBlocks == 0 {
		t.Fatal("二维码应包含黑白模块")
	}
	if strings.TrimSpace(ansi.Strip(rows[0])) != "" || strings.TrimSpace(ansi.Strip(rows[len(rows)-1])) != "" {
		t.Fatal("二维码首尾行应为白色静区")
	}
	if _, err := renderTerminalQR("   "); err == nil {
		t.Fatal("空内容应报错")
	}
}

// TestRenderLoginQRFromImage 校验只有二维码 PNG（QQ 音乐）时能从图片还原出同样的终端二维码。
func TestRenderLoginQRFromImage(t *testing.T) {
	const content = "https://example.com/qq-login?token=abc123"
	want, err := renderTerminalQR(content)
	if err != nil {
		t.Fatalf("渲染 URL 二维码失败: %v", err)
	}
	q, err := qrcode.New(content, qrcode.Low)
	if err != nil {
		t.Fatalf("生成测试二维码失败: %v", err)
	}
	// 负数尺寸让每个模块为 3×3 像素（带默认白色边框），模拟 QQ 音乐返回的 PNG。
	pngBytes, err := q.PNG(-3)
	if err != nil {
		t.Fatalf("生成测试 PNG 失败: %v", err)
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	got, err := renderLoginQR(&model.QRLoginSession{Source: "qq", Key: "opaque-session-key", ImageURL: uri})
	if err != nil {
		t.Fatalf("从 PNG 渲染二维码失败: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("PNG 还原的行数 %d 与直接编码 %d 不一致", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 行模块与直接编码不一致", i)
		}
	}
	// 裸 PNG 字节也可以。
	if _, err := renderLoginQR(&model.QRLoginSession{Source: "qq", ImageURL: string(pngBytes)}); err != nil {
		t.Fatalf("裸 PNG 应可渲染: %v", err)
	}
	// 损坏的 data URI、非二维码图片与空会话都应给出错误而不是崩溃。
	if _, err := renderLoginQR(&model.QRLoginSession{Source: "qq", ImageURL: "data:image/png;base64,!!!"}); err == nil {
		t.Fatal("非法 base64 应报错")
	}
	if _, err := renderLoginQR(&model.QRLoginSession{Source: "qq"}); err == nil {
		t.Fatal("空会话应报错")
	}
}

func fakeLoginSources(t *testing.T, login func() (*model.QRLoginSession, error), check func(string) (*model.QRLoginResult, error)) *App {
	t.Helper()
	app := newTestApp(t)
	app.sources = []*catalog.Source{
		{ID: "netease", Name: "网易云音乐", LoginFn: login, CheckLoginFn: check},
	}
	app.accountCookies = map[string]string{}
	return app
}

func TestAccountsQRLoginFlowPersistsCookie(t *testing.T) {
	session := &model.QRLoginSession{
		Source: "netease", Key: "k-123", URL: "https://music.163.com/login?codekey=k-123",
	}
	var checkKeys []string
	app := fakeLoginSources(t,
		func() (*model.QRLoginSession, error) { return session, nil },
		func(key string) (*model.QRLoginResult, error) {
			checkKeys = append(checkKeys, key)
			return &model.QRLoginResult{Source: "netease", Key: key, Status: model.QRLoginStatusWaiting}, nil
		},
	)
	app.width, app.height = 110, 40

	// u 打开账号浮层，列出支持扫码登录的平台及登录状态。
	if _, cmd := app.Update(runeKey('u')); cmd != nil {
		t.Fatal("打开账号浮层不应触发命令")
	}
	if !app.accounts.open {
		t.Fatal("按 u 应打开账号浮层")
	}
	list := app.viewAccounts(110, 40)
	for _, want := range []string{"账号登录", "网易云音乐", "未登录"} {
		if !strings.Contains(ansi.Strip(list), want) {
			t.Fatalf("账号列表应包含 %q，实际：\n%s", want, ansi.Strip(list))
		}
	}
	if hint := app.statusHint(); !strings.Contains(ansi.Strip(hint), "扫码登录") {
		t.Fatalf("账号浮层状态栏应提示扫码登录，实际 %q", ansi.Strip(hint))
	}
	if !strings.Contains(ansi.Strip(app.viewStatusBar()), "q 关闭") {
		t.Fatalf("账号浮层状态栏应提示 q 关闭，实际 %q", ansi.Strip(app.viewStatusBar()))
	}

	// enter 开始生成二维码。
	cmd := app.handleAccountsKey("enter")
	if cmd == nil {
		t.Fatal("回车应发起二维码生成")
	}
	if !app.accounts.loading || app.accounts.sourceID != "netease" {
		t.Fatalf("应进入 loading 状态，实际 %+v", app.accounts)
	}
	msg, ok := cmd().(loginQRMsg)
	if !ok {
		t.Fatalf("应返回 loginQRMsg，实际 %T", cmd())
	}
	if msg.err != nil || msg.session == nil {
		t.Fatalf("生成二维码消息异常: %+v", msg)
	}
	pollCmd := app.onLoginQR(msg)
	if pollCmd == nil {
		t.Fatal("拿到二维码后应安排轮询")
	}
	p := &app.accounts
	if p.loading || p.session != session || len(p.qr) == 0 || !strings.Contains(p.message, "扫码") {
		t.Fatalf("二维码状态异常: %+v", p)
	}
	qrView := ansi.Strip(app.viewAccounts(120, 50))
	if !strings.Contains(qrView, "网易云音乐 · 扫码登录") || !strings.Contains(qrView, "请用手机 App 扫码登录") {
		t.Fatalf("扫码页内容异常：\n%s", qrView)
	}
	if !strings.Contains(qrView, "▀") && !strings.Contains(qrView, "▄") && !strings.Contains(qrView, "█") {
		t.Fatal("扫码页应显示二维码字符")
	}

	// 轮询：等待 → 已扫码 → 成功。
	next := app.onLoginPoll(loginPollMsg{gen: msg.gen, sourceID: "netease"})
	if next == nil {
		t.Fatal("轮询应返回查询命令")
	}
	resMsg, ok := next().(loginResultMsg)
	if !ok || resMsg.err != nil {
		t.Fatalf("轮询结果异常: %+v", resMsg)
	}
	if len(checkKeys) != 1 || checkKeys[0] != "k-123" {
		t.Fatalf("轮询应携带二维码 key，实际 %v", checkKeys)
	}
	waitCmd := app.onLoginResult(resMsg)
	if waitCmd == nil || p.status != model.QRLoginStatusWaiting || !strings.Contains(p.message, "等待扫码") {
		t.Fatalf("等待扫码状态异常: %+v", p)
	}
	if c := app.onLoginResult(loginResultMsg{gen: msg.gen, sourceID: "netease", result: &model.QRLoginResult{Status: model.QRLoginStatusScanned}}); c == nil {
		t.Fatal("已扫码后应继续轮询")
	}
	if p.status != model.QRLoginStatusScanned || !strings.Contains(p.message, "确认") {
		t.Fatalf("已扫码状态异常: %+v", p)
	}

	const cookie = "MUSIC_U=abc123; __csrf=xyz"
	if c := app.onLoginResult(loginResultMsg{gen: msg.gen, sourceID: "netease", result: &model.QRLoginResult{Status: model.QRLoginStatusSuccess, Cookie: cookie}}); c != nil {
		t.Fatal("登录成功后应停止轮询")
	}
	if app.accountCookies["netease"] != cookie {
		t.Fatalf("内存中的 Cookie 应为 %q，实际 %q", cookie, app.accountCookies["netease"])
	}
	if got := app.store.Setting(accountCookiePrefix + "netease"); got != cookie {
		t.Fatalf("Cookie 应持久化到 settings，实际 %q", got)
	}
	if !app.accountLoggedIn("netease") || !strings.Contains(app.noticeText, "登录成功") {
		t.Fatalf("应标记已登录并提示成功：notice=%q", app.noticeText)
	}
	doneView := ansi.Strip(app.viewAccounts(120, 50))
	if !strings.Contains(doneView, "已登录") || !strings.Contains(doneView, "登录成功") {
		t.Fatalf("成功页应显示已登录：\n%s", doneView)
	}

	// 回到列表后显示已登录；重启进程（重新 New）后 Cookie 与收藏态仍在。
	app.handleAccountsKey("esc")
	if app.accounts.sourceID != "" || !strings.Contains(app.viewAccounts(110, 40), "已登录") {
		t.Fatal("esc 应回到平台列表并显示已登录")
	}
	reopened := New(catalog.New(), app.store, media.NewPlayer(catalog.New(), nil, 0.5))
	reopened.width, reopened.height = 110, 40
	reopened.openAccounts()
	if reopened.accountCookies["netease"] != cookie || !reopened.accountLoggedIn("netease") {
		t.Fatalf("重启后应恢复登录态，实际 %v", reopened.accountCookies)
	}

	// x 退出登录：清掉内存与持久化 Cookie。
	app.handleAccountsKey("x")
	if app.accountLoggedIn("netease") || app.accountCookies["netease"] != "" {
		t.Fatal("x 应清除内存中的登录态")
	}
	if got := app.store.Setting(accountCookiePrefix + "netease"); got != "" {
		t.Fatalf("x 应清除持久化 Cookie，实际 %q", got)
	}
	if !strings.Contains(app.accounts.message, "已退出") {
		t.Fatalf("退出登录后应给出提示，实际 %q", app.accounts.message)
	}
	app.handleAccountsKey("x")
	if !strings.Contains(app.accounts.message, "尚未登录") {
		t.Fatalf("重复 x 应提示尚未登录，实际 %q", app.accounts.message)
	}
}

func TestAccountsStaleMessagesIgnoredAndErrors(t *testing.T) {
	var failLogin bool
	app := fakeLoginSources(t,
		func() (*model.QRLoginSession, error) {
			if failLogin {
				return nil, errors.New("网络不可用")
			}
			return &model.QRLoginSession{Source: "netease", Key: "k", URL: "https://example.com/qr"}, nil
		},
		func(key string) (*model.QRLoginResult, error) { return nil, errors.New("超时") },
	)
	app.openAccounts()
	cmd := app.handleAccountsKey("enter")
	qrMsg := cmd().(loginQRMsg)

	// 生成失败：显示错误，不轮询，enter 可重试。
	failLogin = true
	app.accounts.session = nil
	if c := app.onLoginQR(loginQRMsg{gen: app.accounts.gen, sourceID: "netease", err: errors.New("boom")}); c != nil {
		t.Fatal("生成失败不应安排轮询")
	}
	if !strings.Contains(app.accounts.errText, "boom") || app.accounts.loading {
		t.Fatalf("错误状态异常: %+v", app.accounts)
	}
	if !strings.Contains(ansi.Strip(app.viewAccounts(100, 30)), "boom") {
		t.Fatal("扫码页应展示错误信息")
	}
	// esc 取消回列表；旧的生成结果与轮询消息都被丢弃。
	app.handleAccountsKey("esc")
	if app.accounts.sourceID != "" || app.accounts.open != true {
		t.Fatalf("esc 应取消扫码回到列表: %+v", app.accounts)
	}
	if c := app.onLoginQR(qrMsg); c != nil || app.accounts.session != nil {
		t.Fatal("取消后应忽略过期二维码结果")
	}
	if c := app.onLoginResult(loginResultMsg{gen: qrMsg.gen, sourceID: "netease", result: &model.QRLoginResult{Status: model.QRLoginStatusSuccess, Cookie: "x"}}); c != nil || app.accountCookies["netease"] != "" {
		t.Fatal("取消后应忽略过期成功结果")
	}

	// 过期与失败状态：停止轮询，enter 重新生成（即使旧 session 指针还在）。
	app.accounts.sourceID = "netease"
	app.accounts.session = &model.QRLoginSession{Key: "k", URL: "https://example.com/qr"}
	app.accounts.qr = []string{"x"}
	if c := app.onLoginResult(loginResultMsg{gen: app.accounts.gen, sourceID: "netease", result: &model.QRLoginResult{Status: model.QRLoginStatusExpired}}); c != nil {
		t.Fatal("二维码过期应停止轮询")
	}
	if !strings.Contains(app.accounts.message, "过期") || len(app.accounts.qr) != 0 {
		t.Fatalf("过期状态异常: %+v", app.accounts)
	}
	if !strings.Contains(ansi.Strip(app.viewAccounts(100, 30)), "过期") {
		t.Fatal("过期后页面应提示重新生成")
	}
	retry := app.handleAccountsKey("enter")
	if retry == nil || !app.accounts.loading || app.accounts.session != nil {
		t.Fatalf("过期后 enter 应重新生成: %+v", app.accounts)
	}
	app.accounts.loading = false
	app.accounts.session = &model.QRLoginSession{Key: "k2", URL: "https://example.com/qr2"}
	if c := app.onLoginResult(loginResultMsg{gen: app.accounts.gen, sourceID: "netease", result: &model.QRLoginResult{Status: model.QRLoginStatusFailed, Message: "被拒绝"}}); c != nil {
		t.Fatal("失败应停止轮询")
	}
	if app.accounts.errText != "被拒绝" || !strings.Contains(app.accounts.message, "enter") {
		t.Fatalf("失败状态异常: %+v", app.accounts)
	}

	// 查询出错：展示错误并继续轮询；轮询命令执行后的错误被保留并重新安排轮询。
	poll := app.onLoginPoll(loginPollMsg{gen: app.accounts.gen, sourceID: "netease"})
	if poll == nil {
		t.Fatal("轮询应返回查询命令")
	}
	res := poll().(loginResultMsg)
	if res.err == nil {
		t.Fatal("模拟的查询错误应随消息返回")
	}
	app.accounts.status = ""
	if c := app.onLoginResult(res); c == nil {
		t.Fatal("查询出错应稍后重试")
	}
	if !strings.Contains(app.accounts.errText, "超时") {
		t.Fatalf("应展示查询错误，实际 %q", app.accounts.errText)
	}

	// 高度不足时退化为链接文本，放大后恢复二维码。
	app.accounts.errText = ""
	app.accounts.message = "请用手机 App 扫码登录"
	app.accounts.status = ""
	app.accounts.session = &model.QRLoginSession{Key: "k3", URL: "https://example.com/qr"}
	app.accounts.qr, _ = renderTerminalQR("https://example.com/qr")
	small := ansi.Strip(app.viewAccounts(100, 20))
	if !strings.Contains(small, "放大窗口") || !strings.Contains(small, "https://example.com/qr") {
		t.Fatalf("高度不足时应提示放大并给出链接：\n%s", small)
	}
	if strings.Contains(small, "▀") || strings.Contains(small, "▄") || strings.Contains(small, "█") {
		t.Fatalf("高度不足时不应硬塞被截断的二维码：\n%s", small)
	}
	large := ansi.Strip(app.viewAccounts(120, 50))
	if strings.Contains(large, "放大窗口") || (!strings.Contains(large, "▀") && !strings.Contains(large, "█")) {
		t.Fatalf("高度足够时应显示二维码：\n%s", large)
	}

	// q 关闭浮层；关闭后账号浮层不再响应 viewStatusBar 的返回提示。
	app.handleAccountsKey("q")
	if app.accounts.open || app.accounts.sourceID != "" {
		t.Fatalf("q 应关闭账号浮层: %+v", app.accounts)
	}
}

func TestAccountsOnlyFourPlatformsHaveLogin(t *testing.T) {
	app := newTestApp(t)
	var ids []string
	for _, src := range app.accountSources() {
		ids = append(ids, src.ID)
	}
	want := []string{"netease", "qq", "kugou", "bilibili"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("可登录平台应为 %v，实际 %v", want, ids)
	}
	for _, src := range app.sources {
		switch src.ID {
		case "netease", "qq", "kugou", "bilibili":
			if !src.HasLogin() {
				t.Fatalf("%s 应支持扫码登录", src.ID)
			}
		default:
			if src.HasLogin() {
				t.Fatalf("%s 未接入登录，不应出现在账号列表", src.ID)
			}
		}
	}
	app.openAccounts()
	if !strings.Contains(ansi.Strip(app.viewContent()), "账号登录") {
		t.Fatal("viewMain 应渲染账号登录浮层")
	}
	app.handleAccountsKey("j")
	app.handleAccountsKey("j")
	if app.accounts.cursor != 2 {
		t.Fatalf("j 应下移光标，实际 %d", app.accounts.cursor)
	}
	app.handleAccountsKey("k")
	if app.accounts.cursor != 1 {
		t.Fatalf("k 应上移光标，实际 %d", app.accounts.cursor)
	}
	// 浮层打开时屏蔽底层按键；点击也不穿透。
	if _, cmd := app.Update(runeKey('s')); cmd != nil || app.picker.open {
		t.Fatal("账号浮层打开时不应触发来源选择")
	}
	app.handleClick(10, 10)
	if !app.accounts.open {
		t.Fatal("点击账号浮层不应穿透关闭")
	}
	// esc 关闭。
	if _, cmd := app.Update(tea.KeyPressMsg{Code: tea.KeyEsc}); cmd != nil || app.accounts.open {
		t.Fatal("esc 应关闭账号列表")
	}
}

// TestAccountEntryVisibleAndClickable 校验登录提示是 MUSIC TUI 品牌行右侧的淡色小字，
// 不再在导航下面占一整行；这段小字可以点击打开账号浮层。
func TestAccountEntryVisibleAndClickable(t *testing.T) {
	app := newTestApp(t)
	out := ansi.Strip(app.viewContent())
	firstLine := strings.Split(out, "\n")[0]
	if !strings.Contains(firstLine, "MUSIC TUI") || !strings.Contains(firstLine, "u 登录") {
		t.Fatalf("侧栏品牌行右侧应显示淡色「u 登录」提示：\n%s", out)
	}
	if strings.Contains(out, "账号登录 · u") {
		t.Fatalf("导航下方不应再出现整行账号登录按钮：\n%s", out)
	}
	if !app.accountHitOK {
		t.Fatal("渲染主界面后应登记品牌行登录提示的点击区")
	}
	hit := app.accountHit
	if hit.y0 != 0 || hit.y1 != 0 || hit.x0 <= styledWidth(" MUSIC TUI") || hit.x1 < hit.x0 {
		t.Fatalf("品牌行登录提示的点击区应只在右侧几个字上: %+v", hit)
	}
	if _, cmd := app.handleClick((hit.x0+hit.x1)/2, hit.y0); cmd != nil || !app.accounts.open {
		t.Fatalf("点击品牌行登录提示应打开账号浮层: open=%v", app.accounts.open)
	}
	// 登录后提示保持克制（仍可进入账号管理），不再占一整行显示登录计数。
	app.accounts.open = false
	app.accountCookies["netease"] = "MUSIC_U=test"
	out = ansi.Strip(app.viewContent())
	if !strings.Contains(strings.Split(out, "\n")[0], "u 登录") || strings.Contains(out, "账号登录 · u") {
		t.Fatalf("登录后品牌行仍应保留淡色账号入口：\n%s", out)
	}
}

// TestCompactAccountEntryAndClick 校验窄屏没有侧栏时，顶部导航仍显示账号入口且可点击。
func TestCompactAccountEntryAndClick(t *testing.T) {
	app := newTestApp(t)
	app.width, app.height = 80, 34
	out := ansi.Strip(app.viewContent())
	firstLine := strings.Split(out, "\n")[0]
	if !strings.Contains(firstLine, "MUSIC TUI") || !strings.Contains(firstLine, "u 登录") {
		t.Fatalf("窄屏也应把「u 登录」小字放在 MUSIC TUI 旁边：\n%s", out)
	}
	if strings.Contains(out, "账号登录 · u") {
		t.Fatalf("窄屏顶部不应出现旧的整行登录按钮：\n%s", out)
	}
	if !app.accountHitOK {
		t.Fatal("窄屏品牌后的登录提示应登记点击区")
	}
	hit := app.accountHit
	if hit.y0 != 0 || hit.y1 != 0 {
		t.Fatalf("登录提示应位于品牌行: %+v", hit)
	}
	app.handleClick((hit.x0+hit.x1)/2, hit.y0)
	if !app.accounts.open {
		t.Fatal("点击品牌后的「u 登录」应打开账号浮层")
	}
	app.handleAccountsKey("q")
	app.accountCookies["netease"] = "MUSIC_U=test"
	app.accountCookies["qq"] = "qm_keyst=test"
	out = ansi.Strip(app.viewContent())
	if !strings.Contains(strings.Split(out, "\n")[0], "u 登录") || strings.Contains(out, "u 账号 2/4") {
		t.Fatalf("窄屏登录多个平台后也只保留品牌旁的淡色登录提示：\n%s", out)
	}
}
