package catalog

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// 榜单和专辑里的部分 hash 会标记成付费资源，同一首歌通常还有可播版本；
// 原链接失败时按同源、跨源的顺序回退。

const (
	altMaxCandidates = 4 // 最多真正尝试几个候选版本
	altSearchWait    = 400 * time.Millisecond
	altSearchBudget  = 12 * time.Second // 单次回退搜索的超时
	altPerStream     = 12 * time.Second // 单个候选的取流超时
	altMaxGap        = 8                // 允许的时长差（秒），避免放到不同录音
	altUnknownGap    = 8                // 时长未知时给的差距，可播但排在已知时长之后
	altSearchLimit   = 15               // 每个来源取前几条候选
)

// ResolveInfo 是一次取流的结果，带上「实际播的是哪个版本」的信息供界面提示。
type ResolveInfo struct {
	URL        string
	Ext        string // 实际音频格式，未知时为空
	AltTitle   string // 实际播放的版本歌名
	AltSource  string // 实际播放的来源名称
	SameSource bool   // 是否只是同源换了版本
	Reason     string // 原版本失败的原因
}

// Swapped 报告本次播放是否换用了别的版本。
func (i ResolveInfo) Swapped() bool { return i.AltTitle != "" }

// Note 返回一句给界面展示的换源提示，未换源时为空。
func (i ResolveInfo) Note() string {
	if !i.Swapped() {
		return ""
	}
	if i.SameSource {
		return fmt.Sprintf("原版本不可播，已换用同源的可播版本《%s》", i.AltTitle)
	}
	return fmt.Sprintf("原版本不可播，已自动换到「%s」的《%s》", i.AltSource, i.AltTitle)
}

// ResolveStream 解析播放地址，原链接失败时在同源、再跨源找同名可播版本。
func (c *Catalog) ResolveStream(ctx context.Context, song Song) (ResolveInfo, error) {
	src, ok := c.Source(song.SourceID)
	if !ok {
		return ResolveInfo{}, fmt.Errorf("未知音乐源: %s", song.SourceID)
	}
	if src.StreamFn == nil {
		return ResolveInfo{}, fmt.Errorf("%s 不支持在线播放", src.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	url, err := streamOnce(ctx, src, song)
	if err == nil {
		return ResolveInfo{URL: url}, nil
	}
	if ctx.Err() == nil {
		if info, ok := c.streamAltVersion(ctx, song, src, err); ok {
			return info, nil
		}
	}
	return ResolveInfo{}, fmt.Errorf("%s 获取播放地址失败: %w%s", src.Name, err, streamHint(err))
}

// streamOnce 带重试地取一次播放地址。
func streamOnce(ctx context.Context, src *Source, song Song) (string, error) {
	return retry(ctx, 3, 700*time.Millisecond,
		func() (string, error) {
			raw := song.Song
			return src.StreamFn(&raw)
		},
		func(v string) bool { return strings.TrimSpace(v) != "" },
	)
}

type altCandidate struct {
	src   *Source
	song  Song
	order int // 来源顺序，用于稳定排序
	gap   int // 与原曲的时长差
	same  bool
}

// streamAltVersion 按「同源优先、时长最接近优先」的顺序试播候选版本。
func (c *Catalog) streamAltVersion(ctx context.Context, song Song, origin *Source, cause error) (ResolveInfo, bool) {
	keyword := strings.TrimSpace(song.Title() + " " + strings.TrimSpace(song.Artist))
	if keyword == "" {
		return ResolveInfo{}, false
	}

	cands := c.searchAlternatives(ctx, song, keyword)
	tried := 0
	for _, cand := range cands {
		if tried >= altMaxCandidates || ctx.Err() != nil {
			break
		}
		tried++

		attemptCtx, cancel := context.WithTimeout(ctx, altPerStream)
		url, err := call(attemptCtx, func() (string, error) {
			raw := cand.song.Song
			return cand.src.StreamFn(&raw)
		})
		cancel()
		if err != nil || strings.TrimSpace(url) == "" {
			continue
		}
		return ResolveInfo{
			URL:        strings.TrimSpace(url),
			Ext:        cand.song.Ext,
			AltTitle:   cand.song.Title(),
			AltSource:  cand.src.Name,
			SameSource: cand.src.ID == origin.ID,
			Reason:     cause.Error(),
		}, true
	}
	return ResolveInfo{}, false
}

// searchAlternatives 并发地在所有来源里搜同名同曲版本，返回排好序的候选。
func (c *Catalog) searchAlternatives(ctx context.Context, song Song, keyword string) []altCandidate {
	ch := make(chan struct {
		idx   int
		songs []Song
	}, len(c.sources))

	launched := 0
	for i, src := range c.sources {
		if src.SearchFn == nil || src.StreamFn == nil {
			continue
		}
		launched++
		go func(i int, src *Source) {
			sctx, cancel := context.WithTimeout(ctx, altSearchBudget)
			defer cancel()
			// 部分平台被风控时会返回 200 + 空列表，多试一次再放弃。
			raw, err := retry(sctx, 2, altSearchWait,
				func() ([]model.Song, error) { return src.SearchFn(keyword) },
				nonEmptySongs,
			)
			if err != nil {
				ch <- struct {
					idx   int
					songs []Song
				}{idx: i}
				return
			}
			ch <- struct {
				idx   int
				songs []Song
			}{idx: i, songs: wrapAll(src, raw, altSearchLimit)}
		}(i, src)
	}

	buckets := make(map[int][]Song, launched)
	for n := 0; n < launched; n++ {
		r := <-ch
		buckets[r.idx] = r.songs
	}

	out := make([]altCandidate, 0, 16)
	for i, src := range c.sources {
		for _, cand := range buckets[i] {
			if cand.Key() == song.Key() || !sameVersion(song, cand) {
				continue
			}
			out = append(out, altCandidate{
				src:   src,
				song:  cand,
				order: i,
				gap:   durationGap(song.Duration, cand.Duration),
				same:  src.ID == song.SourceID,
			})
		}
	}
	// 同源的排前面：音质、歌词、封面都更贴近用户点的那一条。
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].same != out[j].same {
			return out[i].same
		}
		if out[i].gap != out[j].gap {
			return out[i].gap < out[j].gap
		}
		return out[i].order < out[j].order
	})
	return out
}

// streamHint 针对常见的「付费 / 风控」失败补充一句可操作的建议。
func streamHint(err error) string {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "errcode") || strings.Contains(msg, "paid") || strings.Contains(msg, "vip") {
		return "（该版本可能是付费资源，同源与跨源都没找到可播的同名版本；可按 s 换源）"
	}
	return "（可按 s 换源，或稍后重试）"
}

// sameVersion 判断两首歌是否同一首的不同版本：同名、歌手有交集、时长接近。
func sameVersion(a, b Song) bool {
	if !sameTitle(a.Title(), b.Title()) {
		return false
	}
	if !artistOverlap(a.Singer(), b.Singer()) {
		return false
	}
	// 时长差太多说明不是同一录音（现场版、remix）。
	return durationGap(a.Duration, b.Duration) <= altMaxGap
}

// durationGap 返回两个时长的秒差；任一方未知时返回中间值，排序靠后。
func durationGap(a, b int) int {
	if a <= 0 || b <= 0 {
		return altUnknownGap
	}
	return absInt(a - b)
}

var (
	versionNonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	artistSep      = regexp.MustCompile(`[/、&,，;；]|\b(feat|ft)\.?`)
)

// sameTitle 忽略大小写、空格与标点后比较歌名。
func sameTitle(a, b string) bool {
	na, nb := normText(a), normText(b)
	return na != "" && na == nb
}

func normText(s string) string {
	return versionNonWord.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "")
}

// artistOverlap 判断两个歌手串是否有交集，兼容「A/B」「A、B」「A feat. B」写法。
func artistOverlap(a, b string) bool {
	as, bs := artistTokens(a), artistTokens(b)
	if len(as) == 0 || len(bs) == 0 {
		return normText(a) == normText(b)
	}
	for _, x := range as {
		for _, y := range bs {
			if x == y {
				return true
			}
		}
	}
	return false
}

func artistTokens(s string) []string {
	parts := strings.Split(artistSep.ReplaceAllString(strings.ToLower(s), ","), ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = normText(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
