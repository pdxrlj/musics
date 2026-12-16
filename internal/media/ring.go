package media

import (
	"context"
	"fmt"
	"os"
	"time"

	"music_demo/internal/catalog"
)

// defaultRingSize 是环形音频缓存的容量：保留最近使用的 10 首歌，
// 超出后淘汰最久未用的那首并删除它的缓存文件。
const defaultRingSize = 10

// ringEntry 是一首已落盘歌曲的缓存信息：命中后无需再解析地址、也无需重新下载。
type ringEntry struct {
	path    string
	ext     string // 实际用于解码的格式
	note    string // 换源提示
	swapped bool
}

// fetchSlot 表示一次在途的解析+下载，同一首歌的并发请求共用它，避免重复下载。
type fetchSlot struct {
	done     chan struct{}
	prefetch bool
	entry    ringEntry
	err      error
}

// ringLimit 返回环形缓存容量。
func (p *Player) ringLimit() int {
	if p.ringSize > 0 {
		return p.ringSize
	}
	return defaultRingSize
}

// ringGet 查环形缓存；命中时把该歌移到最近使用的位置。
// 文件被外部清理掉时顺手作废该条目，等下次真正播放时重新下载。
func (p *Player) ringGet(key string) (ringEntry, bool) {
	p.ringMu.Lock()
	defer p.ringMu.Unlock()
	e, ok := p.ring[key]
	if !ok {
		return ringEntry{}, false
	}
	if info, err := os.Stat(e.path); err != nil || info.Size() == 0 {
		delete(p.ring, key)
		p.ringOrder = removeKey(p.ringOrder, key)
		return ringEntry{}, false
	}
	p.ringOrder = append(removeKey(p.ringOrder, key), key)
	return e, true
}

// ringPut 写入环形缓存，超出容量时淘汰最久未用的条目并删除它的文件。
func (p *Player) ringPut(key string, e ringEntry) {
	var evicted []string
	p.ringMu.Lock()
	if p.ring == nil {
		p.ring = make(map[string]ringEntry)
	}
	if old, ok := p.ring[key]; ok && old.path != "" && old.path != e.path {
		evicted = append(evicted, old.path)
	}
	p.ring[key] = e
	p.ringOrder = append(removeKey(p.ringOrder, key), key)
	for len(p.ringOrder) > p.ringLimit() {
		old := p.ringOrder[0]
		p.ringOrder = p.ringOrder[1:]
		if oe, ok := p.ring[old]; ok {
			if oe.path != "" && oe.path != e.path {
				evicted = append(evicted, oe.path)
			}
			delete(p.ring, old)
		}
	}
	p.ringMu.Unlock()
	// 删除放到锁外，避免慢磁盘拖住其它查询；正在播放的文件删不掉时忽略，交给 Cache.sweep 兜底。
	for _, path := range evicted {
		_ = os.Remove(path)
	}
}

// removeKey 从切片里移除指定元素，保持其余元素顺序不变。
func removeKey(list []string, target string) []string {
	out := list[:0]
	for _, s := range list {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}

// obtain 返回歌曲的缓存条目：命中环形缓存直接返回；有在途请求（比如预取）就等它完成；
// 否则自己解析地址并下载。同一首歌同一时刻只会有一个解析+下载在跑。
func (p *Player) obtain(ctx context.Context, song catalog.Song, onProgress func(done, total int64)) (ringEntry, error) {
	key := song.Key()
	if e, ok := p.ringGet(key); ok {
		return e, nil
	}
	p.ringMu.Lock()
	if p.ringInflight == nil {
		p.ringInflight = make(map[string]*fetchSlot)
	}
	if slot, ok := p.ringInflight[key]; ok {
		p.ringMu.Unlock()
		select {
		case <-slot.done:
			if slot.err != nil && slot.prefetch {
				// 预取失败不缓存错误：真正要播放时重新解析下载一次。
				return p.obtain(ctx, song, onProgress)
			}
			return slot.entry, slot.err
		case <-ctx.Done():
			return ringEntry{}, ctx.Err()
		}
	}
	slot := &fetchSlot{done: make(chan struct{})}
	p.ringInflight[key] = slot
	p.ringMu.Unlock()

	e, err := p.fetch(ctx, song, onProgress)
	p.completeFetch(key, slot, e, err)
	return e, err
}

// completeFetch 结束一次在途请求并唤醒等待者；成功时写入环形缓存。
func (p *Player) completeFetch(key string, slot *fetchSlot, e ringEntry, err error) {
	slot.entry, slot.err = e, err
	p.ringMu.Lock()
	if cur, ok := p.ringInflight[key]; ok && cur == slot {
		delete(p.ringInflight, key)
	}
	p.ringMu.Unlock()
	if err == nil {
		p.ringPut(key, e)
	}
	close(slot.done)
}

// fetch 解析歌曲地址并把音频下载进缓存（文件按歌曲键命名，地址换了也能命中同一份）。
func (p *Player) fetch(ctx context.Context, song catalog.Song, onProgress func(done, total int64)) (ringEntry, error) {
	if p.cache == nil {
		return ringEntry{}, fmt.Errorf("未配置音频缓存")
	}
	url, ext, note, swapped, err := p.resolve(ctx, song)
	if err != nil {
		return ringEntry{}, fmt.Errorf("解析播放地址失败: %w", err)
	}
	playExt := song.Ext
	if swapped {
		playExt = ext
	}
	path, err := p.cache.FetchKeyed(ctx, song.Key(), url, playExt, onProgress)
	if err != nil {
		return ringEntry{}, err
	}
	return ringEntry{path: path, ext: playExt, note: note, swapped: swapped}, nil
}

// Prefetch 把一首歌预取进环形缓存（解析地址 + 下载音频，但不播放）。
// 已在缓存里、正在播放或已有在途请求时直接返回；失败静默忽略，真正播放时会重试。
func (p *Player) Prefetch(ctx context.Context, song catalog.Song) {
	key := song.Key()
	if _, ok := p.ringGet(key); ok {
		return
	}
	if st := p.Status(); st.Song != nil && st.Song.Key() == key {
		return
	}
	p.ringMu.Lock()
	if p.ringInflight == nil {
		p.ringInflight = make(map[string]*fetchSlot)
	}
	if _, busy := p.ringInflight[key]; busy {
		p.ringMu.Unlock()
		return
	}
	slot := &fetchSlot{done: make(chan struct{}), prefetch: true}
	p.ringInflight[key] = slot
	p.ringMu.Unlock()

	go func() {
		loadCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		e, err := p.fetch(loadCtx, song, nil)
		p.completeFetch(key, slot, e, err)
	}()
}
