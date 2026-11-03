package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/guohuiyuan/music-lib/model"
)

// streamSource 构造只用于取流回退测试的来源，不访问网络。
func streamSource(id, name string, stream func(*model.Song) (string, error), search func(string) ([]model.Song, error)) *Source {
	return &Source{ID: id, Name: name, Badge: name, SearchFn: search, StreamFn: stream}
}

var errPaid = errors.New("kugou song info unavailable, errcode=0")

func TestResolveStreamFallsBackToOtherSource(t *testing.T) {
	origin := streamSource("kugou", "酷狗音乐",
		func(*model.Song) (string, error) { return "", errPaid },
		func(string) ([]model.Song, error) { return nil, nil },
	)
	other := streamSource("migu", "咪咕音乐",
		func(*model.Song) (string, error) { return "https://migu/alt.flac", nil },
		func(string) ([]model.Song, error) {
			return []model.Song{{
				Source: "migu", ID: "m1", Name: "天龙八部之宿敌", Artist: "许嵩", Duration: 264, Ext: "flac",
			}}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, other})
	target := wrap(origin, model.Song{Source: "kugou", ID: "k1", Name: "天龙八部之宿敌", Artist: "许嵩", Duration: 264})

	info, err := cat.ResolveStream(context.Background(), target)
	if err != nil {
		t.Fatalf("跨源回退应成功: %v", err)
	}
	if info.URL != "https://migu/alt.flac" {
		t.Fatalf("应使用回退版本的地址，实际 %q", info.URL)
	}
	if info.SameSource || info.AltSource != "咪咕音乐" || info.AltTitle != "天龙八部之宿敌" {
		t.Fatalf("回退信息不正确: %+v", info)
	}
	if info.Ext != "flac" {
		t.Fatalf("应带出回退版本的真实格式，实际 %q", info.Ext)
	}
	if !strings.Contains(info.Note(), "咪咕音乐") {
		t.Fatalf("提示应说明换到了哪个平台，实际 %q", info.Note())
	}
}

func TestResolveStreamPrefersSameSourceVersion(t *testing.T) {
	origin := streamSource("kugou", "酷狗音乐",
		func(s *model.Song) (string, error) {
			if s.ID == "free" {
				return "https://kugou/free.mp3", nil
			}
			return "", errPaid
		},
		func(string) ([]model.Song, error) {
			return []model.Song{{
				Source: "kugou", ID: "free", Name: "晴天", Artist: "周杰伦", Duration: 269, Ext: "mp3",
			}}, nil
		},
	)
	other := streamSource("migu", "咪咕音乐",
		func(*model.Song) (string, error) { return "https://migu/other.flac", nil },
		func(string) ([]model.Song, error) {
			return []model.Song{{
				Source: "migu", ID: "m1", Name: "晴天", Artist: "周杰伦", Duration: 269, Ext: "flac",
			}}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, other})
	target := wrap(origin, model.Song{Source: "kugou", ID: "paid", Name: "晴天", Artist: "周杰伦", Duration: 269})

	info, err := cat.ResolveStream(context.Background(), target)
	if err != nil {
		t.Fatalf("同源回退应成功: %v", err)
	}
	if info.URL != "https://kugou/free.mp3" || !info.SameSource {
		t.Fatalf("应优先使用同源版本，实际 %+v", info)
	}
}

func TestResolveStreamSkipsDifferentSong(t *testing.T) {
	streamed := 0
	origin := streamSource("kugou", "酷狗音乐",
		func(*model.Song) (string, error) { return "", errPaid },
		func(string) ([]model.Song, error) { return nil, nil },
	)
	other := streamSource("migu", "咪咕音乐",
		func(*model.Song) (string, error) {
			streamed++
			return "https://migu/wrong.mp3", nil
		},
		func(string) ([]model.Song, error) {
			return []model.Song{
				{Source: "migu", ID: "m1", Name: "晴天", Artist: "周杰伦", Duration: 100},        // 时长差太多
				{Source: "migu", ID: "m2", Name: "晴天 (Live)", Artist: "周杰伦", Duration: 269}, // 版本不同
				{Source: "migu", ID: "m3", Name: "晴天", Artist: "孙燕姿", Duration: 269},        // 歌手不同
			}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, other})
	target := wrap(origin, model.Song{Source: "kugou", ID: "paid", Name: "晴天", Artist: "周杰伦", Duration: 269})

	if _, err := cat.ResolveStream(context.Background(), target); err == nil {
		t.Fatal("没有同名可播版本时应返回错误")
	}
	if streamed != 0 {
		t.Fatalf("不该拿不同版本去取流，实际尝试了 %d 次", streamed)
	}
}

func TestResolveInfoNote(t *testing.T) {
	if note := (ResolveInfo{}).Note(); note != "" {
		t.Fatalf("未换源时不应有提示，实际 %q", note)
	}
	same := ResolveInfo{AltTitle: "晴天", AltSource: "酷狗音乐", SameSource: true}.Note()
	if !strings.Contains(same, "同源") || !strings.Contains(same, "晴天") {
		t.Fatalf("同源提示不正确: %q", same)
	}
	cross := ResolveInfo{AltTitle: "晴天", AltSource: "咪咕音乐"}.Note()
	if !strings.Contains(cross, "咪咕音乐") || !strings.Contains(cross, "晴天") {
		t.Fatalf("跨源提示不正确: %q", cross)
	}
}
