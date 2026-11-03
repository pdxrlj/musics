package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// ErrEmptyResult 表示接口返回成功但没有数据。
// 酷狗等平台在风控时会返回 200 + 空列表，调用方需要重试。
var ErrEmptyResult = errors.New("接口返回空结果")

// SourceError 记录单个音乐源在聚合搜索中的失败原因。
type SourceError struct {
	Source  string
	Message string
}

// Catalog 是所有音乐源的统一入口。
type Catalog struct {
	sources []*Source
	byID    map[string]*Source
}

// New 创建使用内置音乐源的 Catalog。
func New() *Catalog {
	return NewWithSources(DefaultSources())
}

// NewWithSources 使用自定义音乐源创建 Catalog（便于测试与扩展）。
func NewWithSources(sources []*Source) *Catalog {
	byID := make(map[string]*Source, len(sources))
	for _, src := range sources {
		byID[src.ID] = src
	}
	return &Catalog{sources: sources, byID: byID}
}

// Sources 返回全部音乐源。
func (c *Catalog) Sources() []*Source { return c.sources }

// Source 按 ID 查找音乐源。
func (c *Catalog) Source(id string) (*Source, bool) {
	src, ok := c.byID[id]
	return src, ok
}

// Search 搜索歌曲，sourceID 为空时并发搜索全部来源并交错合并结果。
func (c *Catalog) Search(ctx context.Context, sourceID, keyword string, perSource int) ([]Song, []SourceError, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil, errors.New("搜索关键词不能为空")
	}
	if perSource <= 0 {
		perSource = 20
	}

	if sourceID != "" {
		src, ok := c.Source(sourceID)
		if !ok {
			return nil, nil, fmt.Errorf("未知音乐源: %s", sourceID)
		}
		songs, err := searchSource(ctx, src, keyword, perSource)
		if err != nil {
			return nil, []SourceError{{Source: src.Name, Message: err.Error()}}, nil
		}
		return songs, nil, nil
	}

	type result struct {
		idx   int
		songs []Song
		err   error
	}
	ch := make(chan result, len(c.sources))
	for i, src := range c.sources {
		go func(i int, src *Source) {
			songs, err := searchSource(ctx, src, keyword, perSource)
			ch <- result{idx: i, songs: songs, err: err}
		}(i, src)
	}

	buckets := make([][]Song, len(c.sources))
	var errs []SourceError
	for range c.sources {
		r := <-ch
		if r.err != nil {
			errs = append(errs, SourceError{Source: c.sources[r.idx].Name, Message: r.err.Error()})
			continue
		}
		buckets[r.idx] = r.songs
	}

	songs := interleave(buckets)
	if len(songs) == 0 && len(errs) == len(c.sources) {
		return nil, errs, errors.New("所有音乐源都搜索失败，请检查网络后重试")
	}
	return songs, errs, nil
}

// HotSongs 获取指定音乐源的热门单曲。
func (c *Catalog) HotSongs(ctx context.Context, sourceID string, limit int) ([]Song, error) {
	src, ok := c.Source(sourceID)
	if !ok {
		return nil, fmt.Errorf("未知音乐源: %s", sourceID)
	}
	if src.HotFn == nil {
		return nil, fmt.Errorf("%s 不支持热门单曲", src.Name)
	}
	if limit <= 0 {
		limit = 50
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	raw, err := retry(ctx, 3, 500*time.Millisecond,
		func() ([]model.Song, error) { return src.HotFn(limit) },
		nonEmptySongs,
	)
	if err != nil {
		return nil, fmt.Errorf("%s 热门单曲获取失败: %w", src.Name, err)
	}
	return wrapAll(src, raw, limit), nil
}

// TopLists 获取指定音乐源的榜单目录。
func (c *Catalog) TopLists(ctx context.Context, sourceID string) ([]model.TopList, error) {
	src, ok := c.Source(sourceID)
	if !ok {
		return nil, fmt.Errorf("未知音乐源: %s", sourceID)
	}
	if src.TopListsFn == nil {
		return nil, fmt.Errorf("%s 不支持排行榜", src.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	lists, err := retry(ctx, 3, 500*time.Millisecond, src.TopListsFn, func(v []model.TopList) bool { return len(v) > 0 })
	if err != nil {
		return nil, fmt.Errorf("%s 榜单目录获取失败: %w", src.Name, err)
	}
	return lists, nil
}

// TopListSongs 获取指定榜单的歌曲，limit<=0 表示不截断。
func (c *Catalog) TopListSongs(ctx context.Context, sourceID, listID string, limit int) ([]Song, error) {
	src, ok := c.Source(sourceID)
	if !ok {
		return nil, fmt.Errorf("未知音乐源: %s", sourceID)
	}
	if src.TopSongsFn == nil {
		return nil, fmt.Errorf("%s 不支持排行榜", src.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	raw, err := retry(ctx, 3, 500*time.Millisecond,
		func() ([]model.Song, error) { return src.TopSongsFn(listID) },
		nonEmptySongs,
	)
	if err != nil {
		return nil, fmt.Errorf("%s 榜单歌曲获取失败: %w", src.Name, err)
	}
	if limit <= 0 {
		limit = len(raw)
	}
	return wrapAll(src, raw, limit), nil
}

// StreamURL 解析歌曲的真实播放地址，失败时会尝试同源同名版本（见 ResolveStream）。
func (c *Catalog) StreamURL(ctx context.Context, song Song) (string, error) {
	info, err := c.ResolveStream(ctx, song)
	if err != nil {
		return "", err
	}
	return info.URL, nil
}

// Lyrics 获取歌词，失败时返回空字符串与错误（调用方可以忽略）。
func (c *Catalog) Lyrics(ctx context.Context, song Song) (string, error) {
	src, ok := c.Source(song.SourceID)
	if !ok {
		return "", fmt.Errorf("未知音乐源: %s", song.SourceID)
	}
	if src.LyricsFn == nil {
		return "", fmt.Errorf("%s 不支持歌词", src.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	raw := song.Song
	text, err := call(ctx, func() (string, error) { return src.LyricsFn(&raw) })
	if err != nil {
		return "", err
	}
	return text, nil
}

// searchSource 在单个来源上搜索，并对「空结果」做退避重试。
func searchSource(ctx context.Context, src *Source, keyword string, limit int) ([]Song, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	raw, err := retry(ctx, 3, 400*time.Millisecond,
		func() ([]model.Song, error) { return src.SearchFn(keyword) },
		nonEmptySongs,
	)
	if err != nil {
		if errors.Is(err, ErrEmptyResult) && src.EmptyHint != "" {
			return nil, fmt.Errorf("%w（%s）", err, src.EmptyHint)
		}
		return nil, err
	}
	return wrapAll(src, raw, limit), nil
}

func wrapAll(src *Source, raw []model.Song, limit int) []Song {
	if limit > 0 && len(raw) > limit {
		raw = raw[:limit]
	}
	songs := make([]Song, 0, len(raw))
	for _, item := range raw {
		songs = append(songs, wrap(src, item))
	}
	return songs
}

func nonEmptySongs(v []model.Song) bool { return len(v) > 0 }

// interleave 把各来源的结果按轮次交错，保证聚合搜索的第一屏覆盖所有平台。
func interleave(buckets [][]Song) []Song {
	var out []Song
	for round := 0; ; round++ {
		added := false
		for _, bucket := range buckets {
			if round < len(bucket) {
				out = append(out, bucket[round])
				added = true
			}
		}
		if !added {
			return out
		}
	}
}
