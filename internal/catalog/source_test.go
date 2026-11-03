package catalog

import "testing"

// TestDefaultSourcesCoverSoda 确保汽水音乐已注册，且具备搜索、榜单、取流与歌词能力。
func TestDefaultSourcesCoverSoda(t *testing.T) {
	var soda *Source
	for _, src := range DefaultSources() {
		if src.ID == "soda" {
			soda = src
		}
	}
	if soda == nil {
		t.Fatal("内置音乐源里缺少汽水音乐")
	}
	if soda.Name == "" || soda.Badge == "" {
		t.Fatalf("汽水源缺少展示信息: %+v", soda)
	}
	if soda.SearchFn == nil || soda.StreamFn == nil || soda.LyricsFn == nil {
		t.Fatal("汽水源应支持搜索、取流与歌词")
	}
	if !soda.HasRanking() {
		t.Fatal("汽水源应支持排行榜")
	}
}

// TestSodaStreamRejectsNilSong 校验取流前的空指针保护。
func TestSodaStreamRejectsNilSong(t *testing.T) {
	if _, err := sodaStream(nil); err == nil {
		t.Fatal("空歌曲应返回错误")
	}
}
