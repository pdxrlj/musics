package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func pickerItemByID(items []pickerItem, id string) (pickerItem, bool) {
	for _, it := range items {
		if it.id == id {
			return it, true
		}
	}
	return pickerItem{}, false
}

// TestSourcePickerListsAllPlatforms 校验推荐 / 排行 / 搜索的来源列表都包含全部 7 个平台，
// 不支持当前页能力的平台带说明保留在列表中，而不是悄悄消失。
func TestSourcePickerListsAllPlatforms(t *testing.T) {
	app := newTestApp(t)
	all := []string{"kugou", "netease", "qq", "kuwo", "migu", "soda", "bilibili"}

	// 搜索页：全部来源 + 7 个平台，都可以选。
	app.tab = TabSearch
	items := app.pickerItems()
	if len(items) != len(all)+1 || items[0].name != "全部来源" {
		t.Fatalf("搜索页来源列表异常: %d 项", len(items))
	}
	for _, id := range all {
		it, ok := pickerItemByID(items, id)
		if !ok || it.note != "" || it.idx < 0 || app.sources[it.idx].ID != id {
			t.Fatalf("搜索页应可选 %s: %+v ok=%v", id, it, ok)
		}
	}

	// 推荐页：5 个支持推荐歌单的平台在前（汽水排第一，保持既有顺序），
	// 咪咕标「无推荐」，哔哩哔哩标「仅搜索」。
	app.tab = TabDiscover
	items = app.pickerItems()
	if len(items) != len(all) {
		t.Fatalf("推荐页来源列表应列出全部 %d 个平台，实际 %d", len(all), len(items))
	}
	if items[0].id != "soda" {
		t.Fatalf("推荐页仍应把汽水排第一，实际 %s", items[0].id)
	}
	for _, it := range items {
		switch it.id {
		case "migu":
			if it.note != "无推荐" || it.idx >= 0 {
				t.Fatalf("推荐页咪咕应标注无推荐且不可直接选: %+v", it)
			}
		case "bilibili":
			if it.note != "仅搜索" || it.idx >= 0 {
				t.Fatalf("推荐页哔哩哔哩应标注仅搜索: %+v", it)
			}
		default:
			if it.note != "" || it.idx < 0 || app.discoverSources[it.idx].ID != it.id {
				t.Fatalf("推荐页 %s 应可直接选择: %+v", it.id, it)
			}
		}
	}

	// 排行页：支持榜单的平台在前，哔哩哔哩以「仅搜索」附在后面。
	app.tab = TabRank
	items = app.pickerItems()
	if len(items) != len(all) {
		t.Fatalf("排行页来源列表应列出全部 %d 个平台，实际 %d", len(all), len(items))
	}
	for _, id := range all {
		it, ok := pickerItemByID(items, id)
		if !ok {
			t.Fatalf("排行页来源列表缺少 %s", id)
		}
		if id == "bilibili" {
			if it.note != "仅搜索" || it.idx >= 0 {
				t.Fatalf("排行页哔哩哔哩应标注仅搜索: %+v", it)
			}
			continue
		}
		if it.note != "" || it.idx < 0 || app.rankSources[it.idx].ID != id {
			t.Fatalf("排行页 %s 应可直接选择: %+v", id, it)
		}
	}
}

// TestSourcePickerUnsupportedRoutesToSearch 校验在推荐 / 排行页选中哔哩哔哩时，
// 不会误改推荐来源，而是切到搜索页并把搜索来源设为哔哩哔哩、聚焦输入框。
func TestSourcePickerUnsupportedRoutesToSearch(t *testing.T) {
	for _, tab := range []Tab{TabDiscover, TabRank} {
		app := newTestApp(t)
		app.tab = tab
		app.search.sourceIdx = -1
		app.openSourcePicker()
		if !app.picker.open {
			t.Fatalf("tab=%d 按 s 应打开来源浮层", tab)
		}
		items := app.pickerItems()
		biliIdx := -1
		for i, it := range items {
			if it.id == "bilibili" {
				biliIdx = i
			}
		}
		if biliIdx < 0 {
			t.Fatalf("tab=%d 来源浮层应列出哔哩哔哩", tab)
		}
		app.picker.cursor = biliIdx
		_ = app.handlePickerKey("enter")
		if app.picker.open {
			t.Fatalf("tab=%d 确认后应关闭来源浮层", tab)
		}
		if app.tab != TabSearch {
			t.Fatalf("tab=%d 选择哔哩哔哩后应转到搜索页，实际 %d", tab, app.tab)
		}
		want := app.sourceIndexByID("bilibili")
		if want < 0 || app.search.sourceIdx != want {
			t.Fatalf("搜索来源应设为哔哩哔哩（%d），实际 %d", want, app.search.sourceIdx)
		}
		if !app.search.focus {
			t.Fatalf("tab=%d 转到搜索页后应聚焦输入框，方便直接输入关键词", tab)
		}
		if !strings.Contains(app.noticeText, "哔哩哔哩") || !strings.Contains(app.noticeText, "搜索页") {
			t.Fatalf("tab=%d 应提示已转到搜索页并使用哔哩哔哩，实际 %q", tab, app.noticeText)
		}
	}
}

// TestSourcePickerCenteredScrollShowsBilibili 校验小窗口下来源浮层以当前项为中心滚动，
// 并且底部始终显示当前位置 / 总数，哔哩哔哩与说明能在当前窗口一眼看到。
func TestSourcePickerCenteredScrollShowsBilibili(t *testing.T) {
	app := newTestApp(t)
	app.width, app.height = 100, 18
	app.tab = TabDiscover
	// 汽水排第一：索引依次为 汽水/酷狗/网易/QQ/酷我/咪咕/哔哩哔哩，当前选到酷我（第 5 项）。
	app.discover.srcIdx = 4
	if app.discoverSources[4].ID != "kuwo" {
		t.Fatalf("测试前提：第 5 个推荐来源应为酷我，实际 %s", app.discoverSources[4].ID)
	}
	app.openSourcePicker()
	out := ansi.Strip(app.viewContent())
	for _, want := range []string{"选择音乐源 · 酷我音乐", "哔哩哔哩", "仅搜索", "5/7"} {
		if !strings.Contains(out, want) {
			t.Fatalf("小窗口来源浮层应包含 %q：\n%s", want, out)
		}
	}
	// 仍应保留当前来源上方的一项（居中窗口覆盖 2~6 项）。
	if !strings.Contains(out, "网易云音乐") {
		t.Fatalf("居中滚动应同时露出当前项上方选项：\n%s", out)
	}
	// 把光标移到最后一项（哔哩哔哩），提示更新为 7/7。
	app.picker.cursor = len(app.pickerItems()) - 1
	out = ansi.Strip(app.viewContent())
	if !strings.Contains(out, "7/7") || !strings.Contains(out, "哔哩哔哩") {
		t.Fatalf("移到最后一项后应显示 7/7 且高亮哔哩哔哩：\n%s", out)
	}
	// 浮层不被裁切，行数和宽度保持窗口约束。
	lines := strings.Split(app.viewContent(), "\n")
	if len(lines) != app.height {
		t.Fatalf("浮层行数应为 %d，实际 %d", app.height, len(lines))
	}
	for i, line := range lines {
		if w := styledWidth(line); w > app.width {
			t.Fatalf("第 %d 行宽度 %d 超过窗口 %d", i+1, w, app.width)
		}
	}
}

// TestSourcePickerClickUnsupportedRoutesToSearch 校验鼠标点击哔哩哔哩行与键盘确认行为一致。
func TestSourcePickerClickUnsupportedRoutesToSearch(t *testing.T) {
	app := newTestApp(t)
	app.tab = TabRank
	app.rank.srcIdx = 0
	app.openSourcePicker()
	_ = app.viewContent()
	items := app.pickerItems()
	biliIdx := -1
	for i, it := range items {
		if it.id == "bilibili" {
			biliIdx = i
		}
	}
	if biliIdx < 0 || biliIdx < app.picker.geom.start || biliIdx >= app.picker.geom.start+app.picker.geom.count {
		t.Fatalf("默认尺寸下应能看到哔哩哔哩行: idx=%d geom=%+v", biliIdx, app.picker.geom)
	}
	y := app.picker.geom.top + (biliIdx - app.picker.geom.start)
	app.handleClick(40, y)
	if app.tab != TabSearch || app.search.sourceIdx != app.sourceIndexByID("bilibili") {
		t.Fatalf("点击哔哩哔哩应切到搜索页并选择该来源: tab=%d sourceIdx=%d", app.tab, app.search.sourceIdx)
	}
	if app.rank.srcIdx != 0 {
		t.Fatalf("不应改动排行来源，实际 %d", app.rank.srcIdx)
	}
}
