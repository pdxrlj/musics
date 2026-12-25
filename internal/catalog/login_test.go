package catalog

import "testing"

// TestDefaultSourcesLoginCapabilities 校验只有网易云 / QQ / 酷狗 / B 站挂了扫码登录，
// 汽水（库里的扫码登录尚未调通）、酷我、咪咕不暴露登录入口。
func TestDefaultSourcesLoginCapabilities(t *testing.T) {
	want := map[string]bool{
		"netease": true, "qq": true, "kugou": true, "bilibili": true,
		"kuwo": false, "migu": false, "soda": false,
	}
	for _, src := range DefaultSources() {
		if src.HasLogin() != want[src.ID] {
			t.Fatalf("%s HasLogin=%v，期望 %v", src.ID, src.HasLogin(), want[src.ID])
		}
	}
}

// TestApplyCookiesKeepsSourcePointers 校验重新绑定 Cookie 是就地更新：
// UI 和播放器持有的 *Source 指针在登录 / 退出登录后仍然有效。
func TestApplyCookiesKeepsSourcePointers(t *testing.T) {
	cat := New()
	src, ok := cat.Source("netease")
	if !ok {
		t.Fatal("缺少网易云来源")
	}
	before := src
	cat.ApplyCookies(map[string]string{"netease": "MUSIC_U=test-cookie"})
	if after, _ := cat.Source("netease"); after != before {
		t.Fatal("ApplyCookies 不应替换 *Source 指针")
	}
	if !src.HasLogin() || src.SearchFn == nil || src.StreamFn == nil {
		t.Fatal("重新绑定后来源能力不应丢失")
	}
	cat.ApplyCookies(nil)
	if !src.HasLogin() || src.SearchFn == nil {
		t.Fatal("清空 Cookie 后来源能力不应丢失")
	}
}
