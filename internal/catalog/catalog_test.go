package catalog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

func TestQueueWrapsAround(t *testing.T) {
	songs := []Song{
		{SourceID: "a", Song: model.Song{ID: "1"}},
		{SourceID: "a", Song: model.Song{ID: "2"}},
		{SourceID: "a", Song: model.Song{ID: "3"}},
	}

	var q Queue
	q.Set(songs, 1)

	current, ok := q.Current()
	if !ok || current.ID != "2" {
		t.Fatalf("初始歌曲应为 2，实际 %v", current.ID)
	}

	if next, _ := q.Next(); next.ID != "3" {
		t.Fatalf("下一首应为 3，实际 %s", next.ID)
	}
	if next, _ := q.Next(); next.ID != "1" {
		t.Fatalf("应循环回 1，实际 %s", next.ID)
	}
	if prev, _ := q.Prev(); prev.ID != "3" {
		t.Fatalf("上一首应循环到 3，实际 %s", prev.ID)
	}
}

func TestQueueSetClampsStart(t *testing.T) {
	var q Queue
	q.Set([]Song{{Song: model.Song{ID: "1"}}}, 9)
	if q.Index() != 0 {
		t.Fatalf("越界的起始下标应回落到 0，实际 %d", q.Index())
	}
	if _, ok := q.Jump(5); ok {
		t.Fatal("越界 Jump 应返回 false")
	}
}

func TestSongKeyFallsBackToTitle(t *testing.T) {
	withID := Song{SourceID: "kugou", Song: model.Song{ID: "abc"}}
	if withID.Key() != "kugou:abc" {
		t.Fatalf("Key 应为 kugou:abc，实际 %s", withID.Key())
	}

	noID := Song{SourceID: "migu", Song: model.Song{Name: "晴天", Artist: "周杰伦"}}
	if noID.Key() != "migu:晴天|周杰伦" {
		t.Fatalf("缺少 ID 时应退化为歌名+歌手，实际 %s", noID.Key())
	}
}

// fakeSource 用于验证聚合与重试逻辑，不访问网络。
func fakeSource(id string, results [][]model.Song) *Source {
	attempt := 0
	return &Source{
		ID: id, Name: id, Badge: id,
		SearchFn: func(string) ([]model.Song, error) {
			if attempt >= len(results) {
				return results[len(results)-1], nil
			}
			out := results[attempt]
			attempt++
			return out, nil
		},
	}
}

func TestSearchRetriesEmptyResult(t *testing.T) {
	src := fakeSource("kugou", [][]model.Song{
		{},             // 模拟被风控的第一次请求
		{{Name: "晴天"}}, // 第二次命中
	})
	cat := NewWithSources([]*Source{src})

	songs, errs, err := cat.Search(context.Background(), "kugou", "周杰伦", 10)
	if err != nil {
		t.Fatalf("搜索不应报错: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("不应有来源错误: %+v", errs)
	}
	if len(songs) != 1 || songs[0].Title() != "晴天" {
		t.Fatalf("重试后应拿到 1 首歌曲，实际 %+v", songs)
	}
	if songs[0].SourceID != "kugou" {
		t.Fatalf("来源信息未补齐: %+v", songs[0])
	}
}

func TestSearchAllInterleavesSources(t *testing.T) {
	a := fakeSource("a", [][]model.Song{{{Name: "a1"}, {Name: "a2"}, {Name: "a3"}}})
	b := fakeSource("b", [][]model.Song{{{Name: "b1"}}})
	cat := NewWithSources([]*Source{a, b})

	songs, _, err := cat.Search(context.Background(), "", "x", 10)
	if err != nil {
		t.Fatalf("聚合搜索失败: %v", err)
	}
	got := []string{}
	for _, s := range songs {
		got = append(got, s.Title())
	}
	want := []string{"a1", "b1", "a2", "a3"}
	if len(got) != len(want) {
		t.Fatalf("结果数量不符: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("交错顺序错误，期望 %v，实际 %v", want, got)
		}
	}
}

func TestRetryStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := retry(ctx, 3, 10*time.Millisecond, func() ([]model.Song, error) {
		return nil, nil
	}, nonEmptySongs)
	if err == nil {
		t.Fatal("上下文取消后应返回错误")
	}
}

func TestSearchEmptyResultCarriesHint(t *testing.T) {
	empty := fakeSource("qq", [][]model.Song{{}})
	empty.EmptyHint = "试试换源"
	cat := NewWithSources([]*Source{empty})

	_, errs, err := cat.Search(context.Background(), "qq", "周杰伦", 10)
	if err != nil {
		t.Fatalf("单源搜索不应返回整体错误: %v", err)
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "试试换源") {
		t.Fatalf("空结果应附带提示，实际 %+v", errs)
	}
}

func TestStreamURLUnknownSource(t *testing.T) {
	cat := New()
	if _, err := cat.StreamURL(context.Background(), Song{SourceID: "nope"}); err == nil {
		t.Fatal("未知来源应报错")
	}
}
