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
	altMaxCandidates = 8 // 最多真正尝试几个候选版本
	altSearchWait    = 400 * time.Millisecond
	altSearchBudget  = 12 * time.Second // 单次回退搜索的超时
	altPerStream     = 12 * time.Second // 单个候选的取流超时
	altExactMaxGap   = 25               // 同名同歌手允许的时长差（秒），各平台时长元数据常差十几秒
	altFuzzyMaxGap   = 30               // 标题带噪声（视频站）时允许的时长差（秒）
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

// altMatch 是候选与原曲的匹配强度：精确匹配优先于标题包含匹配。
type altMatch int

const (
	matchNone altMatch = iota
	matchFuzzy
	matchExact
)

type altCandidate struct {
	src   *Source
	song  Song
	order int      // 来源顺序，用于稳定排序
	gap   int      // 与原曲的时长差
	same  bool     // 是否同源
	match altMatch // 匹配强度
}

// streamAltVersion 按「精确匹配优先、同源优先、时长最接近优先」的顺序试播候选版本。
func (c *Catalog) streamAltVersion(ctx context.Context, song Song, origin *Source, cause error) (ResolveInfo, bool) {
	queries := searchQueries(song)
	if len(queries) == 0 {
		return ResolveInfo{}, false
	}

	cands := c.searchAlternatives(ctx, song, queries)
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
			AltTitle:   displayAltTitle(cand.song),
			AltSource:  cand.src.Name,
			SameSource: cand.src.ID == origin.ID,
			Reason:     cause.Error(),
		}, true
	}
	return ResolveInfo{}, false
}

// searchQueries 生成用于回退搜索的关键词组合。
// 视频站对词序和标点很敏感：比如「River - Instrumental Axel Johansson」搜不到目标，
// 换成「axel johansson river instrumental」就能命中。这里保留原关键词，再补上
// 去掉标点的「歌手 歌名」与「歌名 歌手」两种写法，去重后最多 3 条。
func searchQueries(song Song) []string {
	title := strings.TrimSpace(song.Title())
	artist := strings.TrimSpace(song.Artist)
	cleanTitle := queryText(title)
	cleanArtist := queryText(artist)

	var queries []string
	add := func(parts ...string) {
		var fields []string
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				fields = append(fields, part)
			}
		}
		q := strings.Join(fields, " ")
		if q == "" {
			return
		}
		lower := strings.ToLower(q)
		for _, old := range queries {
			if strings.ToLower(old) == lower {
				return
			}
		}
		queries = append(queries, q)
	}
	add(title, artist)
	add(cleanArtist, cleanTitle)
	add(cleanTitle, cleanArtist)
	return queries
}

// queryText 把搜索关键词里的标点去掉并合并空白，便于视频站检索。
func queryText(s string) string {
	s = versionNonWord.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), " ")
	return strings.Join(strings.Fields(s), " ")
}

// searchAlternatives 并发地在所有来源里搜同名同曲版本，返回排好序的候选。
func (c *Catalog) searchAlternatives(ctx context.Context, song Song, queries []string) []altCandidate {
	type searchResult struct {
		idx   int
		songs []Song
	}
	ch := make(chan searchResult, len(c.sources)*len(queries))

	launched := 0
	for i, src := range c.sources {
		if src.SearchFn == nil || src.StreamFn == nil {
			continue
		}
		for _, keyword := range queries {
			launched++
			go func(i int, src *Source, keyword string) {
				sctx, cancel := context.WithTimeout(ctx, altSearchBudget)
				defer cancel()
				// 部分平台被风控时会返回 200 + 空列表，多试一次再放弃。
				raw, err := retry(sctx, 2, altSearchWait,
					func() ([]model.Song, error) { return src.SearchFn(keyword) },
					nonEmptySongs,
				)
				if err != nil {
					ch <- searchResult{idx: i}
					return
				}
				ch <- searchResult{idx: i, songs: wrapAll(src, raw, altSearchLimit)}
			}(i, src, keyword)
		}
	}

	buckets := make(map[int][]Song, len(c.sources))
	seen := make(map[int]map[string]bool, len(c.sources))
	for n := 0; n < launched; n++ {
		r := <-ch
		if seen[r.idx] == nil {
			seen[r.idx] = make(map[string]bool)
		}
		for _, cand := range r.songs {
			key := cand.Key()
			if seen[r.idx][key] {
				continue
			}
			seen[r.idx][key] = true
			buckets[r.idx] = append(buckets[r.idx], cand)
		}
	}

	out := make([]altCandidate, 0, 16)
	for i, src := range c.sources {
		for _, cand := range buckets[i] {
			if cand.Key() == song.Key() {
				continue
			}
			tier, gap, ok := matchVersion(song, cand)
			if !ok {
				continue
			}
			out = append(out, altCandidate{
				src:   src,
				song:  cand,
				order: i,
				gap:   gap,
				same:  src.ID == song.SourceID,
				match: tier,
			})
		}
	}
	// 精确匹配优先；同一档里同源排前面（音质、歌词、封面都更贴近用户点的那一条），
	// 再按时长最接近排序。
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].match != out[j].match {
			return out[i].match > out[j].match
		}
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
	if strings.Contains(msg, "errcode") || strings.Contains(msg, "paid") ||
		strings.Contains(msg, "vip") || strings.Contains(msg, "试听") ||
		strings.Contains(msg, "会员") || strings.Contains(msg, "付费") {
		return "（该版本可能是付费资源，同源与跨源都没找到可播的同名版本；可按 s 换源）"
	}
	return "（可按 s 换源，或稍后重试）"
}

// matchVersion 判断候选是否与原曲同一版本，并返回匹配强度与时长差。
// 精确匹配要求归一化歌名一致、歌手有交集；模糊匹配面向哔哩哔哩这类视频站：
// 标题常带【无损】、副标题、studio_video_xxx 等噪声，歌手字段是 UP 主而不是演唱者，
// 只要一方的歌名包含另一方的全部词、版本标记一致、歌手能对上（字段或标题里）即可。
func matchVersion(target, cand Song) (altMatch, int, bool) {
	gap := durationGap(target.Duration, cand.Duration)
	if sameTitle(target.Title(), cand.Title()) && artistOverlap(target.Singer(), cand.Singer()) {
		if gap <= altExactMaxGap {
			return matchExact, gap, true
		}
		return matchNone, gap, false
	}
	if gap > altFuzzyMaxGap {
		return matchNone, gap, false
	}
	if !titleContains(target.Title(), cand.Title()) && !titleContains(cand.Title(), target.Title()) {
		return matchNone, gap, false
	}
	if hasExtraNoise(target.Title(), cand.Title()) {
		return matchNone, gap, false
	}
	if !sameVersionMarkers(target.Title(), cand.Title()) {
		return matchNone, gap, false
	}
	if !artistMatches(target, cand) {
		return matchNone, gap, false
	}
	return matchFuzzy, gap, true
}

// artistMatches 判断候选是否与原曲同一歌手：优先比较歌手字段；
// 视频站的歌手字段是 UP 主，所以再看演唱者名字是否出现在标题里。
func artistMatches(target, cand Song) bool {
	if artistOverlap(target.Singer(), cand.Singer()) {
		return true
	}
	artist := strings.TrimSpace(target.Artist)
	if artist == "" {
		// 原曲没有歌手信息，只能凭歌名、版本标记与时长判断。
		return true
	}
	return artistInText(artist, cand.Title()) || artistInText(cand.Artist, target.Title())
}

// artistInText 判断歌手名（任一成员）是否出现在文本里。
func artistInText(artist, text string) bool {
	haystack := normText(text)
	if haystack == "" {
		return false
	}
	for _, token := range artistTokens(artist) {
		if token != "" && strings.Contains(haystack, token) {
			return true
		}
	}
	return false
}

// titleContains 判断 a 歌名的每个词是否都出现在 b 歌名里（忽略大小写、空格与标点）。
func titleContains(a, b string) bool {
	tokens := titleTokens(a)
	if len(tokens) == 0 {
		return false
	}
	haystack := normText(b)
	if haystack == "" {
		return false
	}
	for _, token := range tokens {
		if !strings.Contains(haystack, token) {
			return false
		}
	}
	return true
}

// titleTokens 把歌名拆成检索词；去掉歌名里常见但不影响曲目识别的修饰词，
// 并按中英文边界拆分（如「DJ正式版」→「dj」「正式版」），让
// 「River - Instrumental」和「风吹过八千里（DJ正式版）」都能匹配到对应版本。
func titleTokens(title string) []string {
	rawParts := versionNonWord.Split(strings.ToLower(strings.TrimSpace(title)), -1)
	parts := make([]string, 0, len(rawParts)*2)
	for _, part := range rawParts {
		if part == "" {
			continue
		}
		parts = append(parts, splitTitleScripts(part)...)
	}
	out := make([]string, 0, len(parts))
	var all []string
	for _, part := range parts {
		if part == "" {
			continue
		}
		all = append(all, part)
		if titleStopWords[part] {
			continue
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return all
	}
	return out
}

// splitTitleScripts 把连在一起的拉丁字母/数字与中文拆成独立词，例如 dj正式版 → dj、正式版。
func splitTitleScripts(s string) []string {
	var (
		out   []string
		buf   strings.Builder
		last  bool
		first = true
	)
	flush := func() {
		if buf.Len() > 0 {
			out = append(out, buf.String())
			buf.Reset()
		}
	}
	for _, r := range s {
		latin := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if !first && latin != last {
			flush()
		}
		buf.WriteRune(r)
		last = latin
		first = false
	}
	flush()
	return out
}

// titleStopWords 是不用于判定「标题包含」的修饰词，版本差异仍由版本标记检查兜底。
var titleStopWords = map[string]bool{
	"instrumental": true, "inst": true, "the": true, "a": true, "an": true,
	"official": true, "audio": true, "video": true, "mv": true,
	"lyric": true, "lyrics": true,
	"正式版": true, "完整版": true, "原版": true, "版": true,
}

// versionMarkerWords 是会影响版本判断的标记：原曲没有的标记出现在候选标题里，
// 说明是另一个版本（Live、DJ 版、伴奏等），不能拿来顶替。
var versionMarkerWords = []string{
	"remix", "dj", "live", "现场", "伴奏", "纯音乐", "纯享", "翻唱", "cover",
	"加速", "降调", "升调", "慢摇", "女声", "男声", "童声", "铃声", "片段",
	"试听", "nightcore", "spedup", "slowed", "0.8x", "0.9x", "1.1x", "1.2x",
}

func versionMarkers(title string) map[string]bool {
	text := strings.ToLower(title)
	out := make(map[string]bool)
	for _, word := range versionMarkerWords {
		if strings.Contains(text, word) {
			out[word] = true
		}
	}
	return out
}

// sameVersionMarkers 要求两首歌的版本标记完全一致。
func sameVersionMarkers(a, b string) bool {
	ma, mb := versionMarkers(a), versionMarkers(b)
	if len(ma) != len(mb) {
		return false
	}
	for word := range ma {
		if !mb[word] {
			return false
		}
	}
	return true
}

// noiseMarkerWords 是明显不是原曲的标题噪声（鼓谱、教学、翻弹等）：
// 原曲标题里没有这些词时，候选一律跳过。
var noiseMarkerWords = []string{
	"鼓谱", "架子鼓", "简谱", "乐谱", "吉他谱", "钢琴谱", "指弹", "弹唱",
	"教学", "教程", "翻弹", "尤克里里", "贝斯", "打鼓", "鼓点", "口琴",
	"广场舞", "舞蹈教学",
}

func hasExtraNoise(targetTitle, candTitle string) bool {
	target := strings.ToLower(targetTitle)
	cand := strings.ToLower(candTitle)
	for _, word := range noiseMarkerWords {
		if strings.Contains(cand, word) && !strings.Contains(target, word) {
			return true
		}
	}
	return false
}

// studioVideoSuffix 匹配视频站标题末尾的「- studio_video_1795358259462」噪声。
var studioVideoSuffix = regexp.MustCompile(`(?i)\s*-\s*studio_video_\d+(\.\w+)?\s*$`)

// displayAltTitle 把换源后实际播放的版本名整理成适合提示的短标题。
func displayAltTitle(song Song) string {
	title := strings.TrimSpace(studioVideoSuffix.ReplaceAllString(song.Title(), ""))
	title = strings.Join(strings.Fields(strings.ReplaceAll(title, "\u00a0", " ")), " ")
	runes := []rune(title)
	if len(runes) > 28 {
		return string(runes[:28]) + "…"
	}
	return title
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
