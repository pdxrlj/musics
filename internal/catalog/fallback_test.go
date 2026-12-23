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

// TestResolveStreamFallsBackToVideoSource 回归：视频站标题带噪声、歌手字段是 UP 主、
// 时长与音乐平台元数据差十几秒时，也要能把同名版本当作跨源回退候选。
func TestResolveStreamFallsBackToVideoSource(t *testing.T) {
	origin := streamSource("qq", "QQ 音乐",
		func(*model.Song) (string, error) {
			return "", errors.New("no valid download url found or vip required")
		},
		func(string) ([]model.Song, error) { return nil, nil },
	)
	video := streamSource("bilibili", "哔哩哔哩",
		func(*model.Song) (string, error) { return "https://upos/bili.m4s", nil },
		func(string) ([]model.Song, error) {
			return []model.Song{
				// 鼓谱视频，不能当成原曲
				{Source: "bilibili", ID: "BVdrum", Name: "时光胶囊《青丝Remix》架子鼓动态鼓谱", Artist: "帅气迷人的小磊子", Duration: 237},
				// 标题带噪声、歌手是 UP 主、时长与 QQ 元数据差 19 秒，但确实是同一版本
				{Source: "bilibili", ID: "BVok", Name: "青丝\u00a0remix-时光胶囊", Artist: "清晨的武者", Duration: 238},
				{Source: "bilibili", ID: "BVlong", Name: "【Hi-res无损】《青丝》(Remix) - 时光胶囊 - studio_video_1795358259462", Artist: "哈基丞相", Duration: 238},
			}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, video})
	target := wrap(origin, model.Song{Source: "qq", ID: "q1", Name: "青丝 Remix", Artist: "时光胶囊", Duration: 219, Ext: "mp3"})

	info, err := cat.ResolveStream(context.Background(), target)
	if err != nil {
		t.Fatalf("应回退到视频站的可播版本: %v", err)
	}
	if info.URL != "https://upos/bili.m4s" || info.SameSource || info.AltSource != "哔哩哔哩" {
		t.Fatalf("回退信息不正确: %+v", info)
	}
	if strings.Contains(info.AltTitle, "鼓谱") {
		t.Fatalf("不应把鼓谱视频当成原曲: %q", info.AltTitle)
	}
	if !strings.Contains(info.Note(), "哔哩哔哩") {
		t.Fatalf("提示应说明换到了哔哩哔哩，实际 %q", info.Note())
	}
}

// TestResolveStreamSkipsNoiseAndOtherVersions 校验模糊匹配不会把现场版、remix、
// 教学视频或别的歌手的同名歌曲当成原曲。
func TestResolveStreamSkipsNoiseAndOtherVersions(t *testing.T) {
	streamed := 0
	origin := streamSource("qq", "QQ 音乐",
		func(*model.Song) (string, error) { return "", errPaid },
		func(string) ([]model.Song, error) { return nil, nil },
	)
	video := streamSource("bilibili", "哔哩哔哩",
		func(*model.Song) (string, error) {
			streamed++
			return "https://upos/wrong.m4s", nil
		},
		func(string) ([]model.Song, error) {
			return []model.Song{
				{Source: "bilibili", ID: "b1", Name: "青丝 (Live) - 时光胶囊", Artist: "up1", Duration: 292}, // 现场版
				{Source: "bilibili", ID: "b2", Name: "青丝remix-时光胶囊", Artist: "up2", Duration: 238},     // 版本不同
				{Source: "bilibili", ID: "b3", Name: "青丝 - 周杰伦", Artist: "up3", Duration: 292},         // 歌手不符
				{Source: "bilibili", ID: "b4", Name: "架子鼓教学 青丝 时光胶囊", Artist: "up4", Duration: 292},    // 教学视频
			}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, video})
	target := wrap(origin, model.Song{Source: "qq", ID: "q1", Name: "青丝", Artist: "时光胶囊", Duration: 292})

	if _, err := cat.ResolveStream(context.Background(), target); err == nil {
		t.Fatal("没有同名同版本的可播版本时应返回错误")
	}
	if streamed != 0 {
		t.Fatalf("不该拿不同版本去取流，实际尝试了 %d 次", streamed)
	}
}

// TestResolveStreamAllowsDurationDriftForExactMatch 回归：QQ 等平台的时长元数据
// 常与其它平台差十几秒，同名同歌手时不应因为时长差 8 秒以上就被丢掉。
func TestResolveStreamAllowsDurationDriftForExactMatch(t *testing.T) {
	origin := streamSource("qq", "QQ 音乐",
		func(*model.Song) (string, error) { return "", errPaid },
		func(string) ([]model.Song, error) { return nil, nil },
	)
	other := streamSource("kugou", "酷狗音乐",
		func(*model.Song) (string, error) { return "https://kugou/ok.mp3", nil },
		func(string) ([]model.Song, error) {
			return []model.Song{
				{Source: "kugou", ID: "k1", Name: "青丝 Remix", Artist: "时光胶囊", Duration: 237, Ext: "mp3"},
			}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, other})
	target := wrap(origin, model.Song{Source: "qq", ID: "q1", Name: "青丝 Remix", Artist: "时光胶囊", Duration: 219})

	info, err := cat.ResolveStream(context.Background(), target)
	if err != nil {
		t.Fatalf("同名同歌手、时长差 18 秒仍应允许回退: %v", err)
	}
	if info.URL != "https://kugou/ok.mp3" || info.AltSource != "酷狗音乐" {
		t.Fatalf("回退信息不正确: %+v", info)
	}
}

func TestDisplayAltTitleCleansVideoNoise(t *testing.T) {
	if got := displayAltTitle(Song{Song: model.Song{Name: "青丝remix——时光胶囊(TimeCapsule) - studio_video_1725459989989.mp4"}}); got != "青丝remix——时光胶囊(TimeCapsule)" {
		t.Fatalf("应去掉 studio_video 后缀，实际 %q", got)
	}
	if got := displayAltTitle(Song{Song: model.Song{Name: "青丝\u00a0remix-时光胶囊"}}); got != "青丝 remix-时光胶囊" {
		t.Fatalf("应把不间断空格换成普通空格，实际 %q", got)
	}
	if got := displayAltTitle(Song{Song: model.Song{Name: strings.Repeat("长", 40)}}); !strings.HasSuffix(got, "…") || len([]rune(got)) != 29 {
		t.Fatalf("超长标题应截断为 28 字加省略号，实际 %q", got)
	}
}

// TestResolveStreamSearchesQueryVariants 回归：汽水音乐会员曲取流失败时，
// 原始关键词带连字符导致 B 站搜不到目标，换用「歌手 + 去标点歌名」就能命中并自动回退。
func TestResolveStreamSearchesQueryVariants(t *testing.T) {
	origin := streamSource("soda", "汽水音乐",
		func(*model.Song) (string, error) {
			return "", errors.New("汽水音乐只下发了试听片段，会员曲目需要本机安装汽水音乐客户端或配置 QISHUI_SIGNER_URL")
		},
		func(string) ([]model.Song, error) { return nil, nil },
	)
	video := streamSource("bilibili", "哔哩哔哩",
		func(*model.Song) (string, error) { return "https://upos/river.m4s", nil },
		func(keyword string) ([]model.Song, error) {
			// 只有「歌手 + 去标点歌名」这种词序才搜得到；原始连字符写法返回无关结果。
			if strings.ToLower(keyword) == "axel johansson river instrumental" {
				return []model.Song{{
					Source: "bilibili", ID: "BVriver",
					Name: "Axel Johansson - River (Instrumental)", Artist: "泡沫肥皂", Duration: 211, Ext: "m4a",
				}}, nil
			}
			return []model.Song{{
				Source: "bilibili", ID: "BVother", Name: "其他视频", Artist: "up", Duration: 100,
			}}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, video})
	target := wrap(origin, model.Song{
		Source: "soda", ID: "s1", Name: "River - Instrumental", Artist: "Axel Johansson", Duration: 211,
	})

	info, err := cat.ResolveStream(context.Background(), target)
	if err != nil {
		t.Fatalf("应自动回退到哔哩哔哩的可播版本: %v", err)
	}
	if info.URL != "https://upos/river.m4s" || info.AltSource != "哔哩哔哩" {
		t.Fatalf("回退信息不正确: %+v", info)
	}
	if !strings.Contains(info.Note(), "哔哩哔哩") {
		t.Fatalf("提示应说明已换到哔哩哔哩，实际 %q", info.Note())
	}
}

// TestSearchQueriesVariants 校验回退搜索关键词会补充去标点的歌手优先写法。
func TestSearchQueriesVariants(t *testing.T) {
	song := Song{Song: model.Song{Name: "River - Instrumental", Artist: "Axel Johansson"}}
	got := searchQueries(song)
	want := []string{"River - Instrumental Axel Johansson", "axel johansson river instrumental", "river instrumental axel johansson"}
	if len(got) != len(want) {
		t.Fatalf("关键词数量不对: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 个关键词应为 %q，实际 %q", i, want[i], got[i])
		}
	}
}

// TestResolveStreamMatchesDJFormalVersion 回归：汽水音乐的「风吹过八千里（DJ正式版）」
// 会员曲取流失败后，应能匹配酷狗/哔哩哔哩等平台的「DJ版」同曲并自动换源。
func TestResolveStreamMatchesDJFormalVersion(t *testing.T) {
	target := Song{Song: model.Song{
		Name: "风吹过八千里（DJ正式版）", Artist: "苏星婕", Duration: 218,
	}}
	cases := []struct {
		name string
		cand model.Song
	}{
		{"酷狗DJ版", model.Song{Name: "风吹过八千里 (DJ版)", Artist: "苏星婕", Duration: 218}},
		{"B站DJ版", model.Song{Name: "苏星婕 - 风吹过八千里(DJ版)", Artist: "私・念", Duration: 219}},
	}
	for _, tc := range cases {
		cand := wrap(streamSource("bilibili", "哔哩哔哩", nil, nil), tc.cand)
		tier, gap, ok := matchVersion(target, cand)
		if !ok {
			t.Fatalf("%s 应匹配为同一版本", tc.name)
		}
		if tier != matchFuzzy || gap > 1 {
			t.Fatalf("%s 匹配结果不对: tier=%v gap=%d", tc.name, tier, gap)
		}
	}

	// 其它 DJ 版（时长差太多）仍应被拒绝，避免播错版本。
	other := wrap(streamSource("kugou", "酷狗音乐", nil, nil), model.Song{
		Name: "风吹过八千里 (DJ徐子杨版)", Artist: "苏星婕", Duration: 324,
	})
	if _, _, ok := matchVersion(target, other); ok {
		t.Fatal("时长差太多的其它 DJ 版不应匹配")
	}

	// 完整回退：汽水取流失败后应自动换到酷狗可播版本。
	origin := streamSource("soda", "汽水音乐",
		func(*model.Song) (string, error) {
			return "", errors.New("汽水音乐只下发了试听片段，会员曲目需要本机安装汽水音乐客户端或配置 QISHUI_SIGNER_URL")
		},
		func(string) ([]model.Song, error) { return nil, nil },
	)
	kugou := streamSource("kugou", "酷狗音乐",
		func(*model.Song) (string, error) { return "https://kugou/dj.mp3", nil },
		func(string) ([]model.Song, error) {
			return []model.Song{{Source: "kugou", ID: "k1", Name: "风吹过八千里 (DJ版)", Artist: "苏星婕", Duration: 218, Ext: "mp3"}}, nil
		},
	)
	cat := NewWithSources([]*Source{origin, kugou})
	info, err := cat.ResolveStream(context.Background(), wrap(origin, target.Song))
	if err != nil {
		t.Fatalf("应自动换源成功: %v", err)
	}
	if info.URL != "https://kugou/dj.mp3" || info.AltSource != "酷狗音乐" {
		t.Fatalf("换源结果不正确: %+v", info)
	}
}
