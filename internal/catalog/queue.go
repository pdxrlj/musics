package catalog

// Queue 是顺序播放队列，支持循环切换下一首/上一首。
type Queue struct {
	songs []Song
	index int
}

// Set 用给定列表替换队列，并从 start 位置开始。
func (q *Queue) Set(songs []Song, start int) {
	q.songs = append(q.songs[:0], songs...)
	if start < 0 || start >= len(q.songs) {
		start = 0
	}
	q.index = start
}

// Append 追加歌曲，返回追加后的队列长度。
func (q *Queue) Append(songs ...Song) int {
	q.songs = append(q.songs, songs...)
	return len(q.songs)
}

// Current 返回当前歌曲。
func (q *Queue) Current() (Song, bool) {
	if q.index < 0 || q.index >= len(q.songs) {
		return Song{}, false
	}
	return q.songs[q.index], true
}

// Next 前进一首（循环），返回新歌曲。
func (q *Queue) Next() (Song, bool) {
	if len(q.songs) == 0 {
		return Song{}, false
	}
	q.index = (q.index + 1) % len(q.songs)
	return q.songs[q.index], true
}

// Prev 后退一首（循环），返回新歌曲。
func (q *Queue) Prev() (Song, bool) {
	if len(q.songs) == 0 {
		return Song{}, false
	}
	q.index = (q.index - 1 + len(q.songs)) % len(q.songs)
	return q.songs[q.index], true
}

// Jump 跳到指定下标。
func (q *Queue) Jump(i int) (Song, bool) {
	if i < 0 || i >= len(q.songs) {
		return Song{}, false
	}
	q.index = i
	return q.songs[i], true
}

// Index 返回当前下标。
func (q *Queue) Index() int { return q.index }

// IndexOf 返回歌曲键在队列中的下标，不在队列里返回 -1。
func (q *Queue) IndexOf(key string) int {
	for i, s := range q.songs {
		if s.Key() == key {
			return i
		}
	}
	return -1
}

// Len 返回队列长度。
func (q *Queue) Len() int { return len(q.songs) }

// Songs 返回队列的浅拷贝。
func (q *Queue) Songs() []Song {
	out := make([]Song, len(q.songs))
	copy(out, q.songs)
	return out
}
