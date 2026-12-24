package ui

import (
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

// TestGroupCategoriesMatchesDisplayOrder 校验推荐分类按分组重排后，切片下标顺序与左栏展示顺序一致。
// 网易云接口返回的分类在分组之间是交错的（分类与风格混排），若按原始下标 ±1 移动，
// 按一下 ↓ 高亮就会从“分类”组跳到屏幕上很远的“风格”组。
func TestGroupCategoriesMatchesDisplayOrder(t *testing.T) {
	cats := []model.PlaylistCategory{
		{ID: "acg", Name: "ACG", Group: "分类"},
		{ID: "pop", Name: "流行", Group: "风格"},
		{ID: "child", Name: "儿童", Group: "分类"},
		{ID: "rock", Name: "摇滚", Group: "风格"},
		{ID: "campus", Name: "校园", Group: "分类"},
		{ID: "folk", Name: "民谣", Group: "风格"},
	}
	got := groupCategories(cats)
	want := []string{"ACG", "儿童", "校园", "流行", "摇滚", "民谣"}
	if len(got) != len(want) {
		t.Fatalf("重排后条数应为 %d，实际 %d", len(want), len(got))
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("第 %d 项应为 %s，实际 %s", i, name, got[i].Name)
		}
	}
	// 左栏展示顺序（去掉分组标题行）应与重排后的切片下标一一对应。
	rows := buildCatRows(got)
	next := 0
	for _, r := range rows {
		if r.header != "" {
			continue
		}
		if r.idx != next {
			t.Fatalf("展示行下标应连续递增：期望 %d，实际 %d（%s）", next, r.idx, got[r.idx].Name)
		}
		next++
	}
	// 逐项移动：从“校园”按 ↓ 应到“流行”，而不是跳到风格组深处。
	app := newTestApp(t)
	app.tab = TabDiscover
	app.discover.focus = 0
	app.discover.cats = got
	app.discover.catSel = 2
	app.discoverMove(1)
	if app.discover.catSel != 3 || app.discover.cats[app.discover.catSel].Name != "流行" {
		t.Fatalf("从校园下移应到流行，实际选中 %d(%s)", app.discover.catSel, app.discover.cats[app.discover.catSel].Name)
	}
	app.discover.catSel = 0
	app.discoverMove(1)
	if app.discover.catSel != 1 || app.discover.cats[app.discover.catSel].Name != "儿童" {
		t.Fatalf("从 ACG 下移应到儿童，实际选中 %d(%s)", app.discover.catSel, app.discover.cats[app.discover.catSel].Name)
	}
}
