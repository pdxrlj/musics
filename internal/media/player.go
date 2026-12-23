package media

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/effects"
	"github.com/gopxl/beep/v2/speaker"

	"music_demo/internal/catalog"
)

// State 表示播放器状态。
type State int

const (
	StateIdle State = iota
	StateLoading
	StatePlaying
	StatePaused
	StateFinished
	StateError
)

func (s State) String() string {
	switch s {
	case StateLoading:
		return "加载中"
	case StatePlaying:
		return "播放中"
	case StatePaused:
		return "已暂停"
	case StateFinished:
		return "已结束"
	case StateError:
		return "出错"
	default:
		return "空闲"
	}
}

// Status 是播放器在某一时刻的只读快照。
type Status struct {
	State    State
	Song     *catalog.Song
	Position time.Duration
	Duration time.Duration
	Volume   float64
	Engine   string    // 实际解码器：MP3 / FLAC ...
	Message  string    // 加载中/出错时的描述
	Swap     string    // 原版本不可播、自动换用其它版本时的说明
	Spectrum []float64 // 实时频谱能量（低频→高频，0~1，长度 SpectrumBands）
}

// Resolver 把歌曲解析成可直接下载的音频地址。
type Resolver interface {
	StreamURL(ctx context.Context, song catalog.Song) (string, error)
}

// StreamResolver 是 Resolver 的可选扩展：除地址外还能给出实际格式与换源说明。
type StreamResolver interface {
	ResolveStream(ctx context.Context, song catalog.Song) (catalog.ResolveInfo, error)
}

// 音频输出固定为 44.1kHz，其它采样率的音频统一重采样。
const speakerSampleRate = beep.SampleRate(44100)

var (
	speakerOnce sync.Once
	speakerErr  error
)

func ensureSpeaker() error {
	speakerOnce.Do(func() {
		if err := speaker.Init(speakerSampleRate, speakerSampleRate.N(time.Second/10)); err != nil {
			speakerErr = fmt.Errorf("初始化音频设备失败: %w", err)
		}
	})
	return speakerErr
}

// Player 是在线播放器：解析地址 → 下载缓存 → 解码 → 输出到声卡。
type Player struct {
	resolver Resolver
	cache    *Cache

	mu        sync.RWMutex
	state     State
	song      *catalog.Song
	message   string
	swap      string
	volume    float64
	engine    string
	gen       int
	audioErr  string
	streaming bool // true=边下边播，false=完整下载缓存后再播放

	seeker beep.StreamSeekCloser
	ctrl   *beep.Ctrl
	vol    *effects.Volume
	tap    *spectrumTap
	tail   beep.Streamer
	rate   beep.SampleRate
	total  int

	// 环形音频缓存：最近使用的若干首歌（默认 10 首）直接复用，不重复解析与下载。
	ringSize     int
	ringMu       sync.Mutex
	ring         map[string]ringEntry
	ringOrder    []string // 从最久未用到最近使用
	ringInflight map[string]*fetchSlot
}

// NewPlayer 创建播放器。volume 取值 0~1。
func NewPlayer(resolver Resolver, cache *Cache, volume float64) *Player {
	if volume <= 0 || volume > 1 {
		volume = 0.7
	}
	return &Player{resolver: resolver, cache: cache, state: StateIdle, volume: volume, streaming: true}
}

// SetStreaming 切换播放模式：true 为流式边下边播，false 为完整下载缓存后播放。
func (p *Player) SetStreaming(on bool) {
	p.mu.Lock()
	p.streaming = on
	p.mu.Unlock()
}

// Streaming 返回当前是否为流式播放模式。
func (p *Player) Streaming() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.streaming
}

// CacheStats 返回音频缓存统计。
func (p *Player) CacheStats() (CacheStats, error) {
	if p.cache == nil {
		return CacheStats{}, nil
	}
	return p.cache.Stats()
}

// ClearAudioCache 清空音频缓存，并丢弃内存里的环形缓存记录。
func (p *Player) ClearAudioCache() error {
	if p.cache == nil {
		return nil
	}
	err := p.cache.Clear()
	p.ringMu.Lock()
	p.ring = map[string]ringEntry{}
	p.ringOrder = nil
	p.ringMu.Unlock()
	return err
}

// CacheDir 返回音频缓存目录。
func (p *Player) CacheDir() string {
	if p.cache == nil {
		return ""
	}
	return p.cache.Dir()
}

// Play 异步播放一首歌：先解析地址并下载缓存，再解码输出。
func (p *Player) Play(ctx context.Context, song catalog.Song) {
	gen := p.newGen()

	// speaker.Clear 内部已持锁，外层再加锁会死锁。
	speaker.Clear()

	p.mu.Lock()
	prev := p.seeker
	p.seeker, p.ctrl, p.vol, p.tap, p.tail = nil, nil, nil, nil, nil
	p.state = StateLoading
	p.song = &song
	p.message = "1/4 解析播放地址"
	p.swap = ""
	p.engine = ""
	p.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}

	go func() {
		if err := ensureSpeaker(); err != nil {
			p.fail(gen, err.Error())
			return
		}

		loadCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()

		cached := false
		if _, ok := p.ringGet(song.Key()); ok {
			cached = true
			p.setMessage(gen, "命中缓存 · 解码音频")
		}
		if p.Streaming() {
			if p.tryStream(gen, loadCtx, song) {
				return
			}
			// 流式不支持的格式（如 m4a）或初始化失败时回退到完整缓存路径。
			p.setMessage(gen, "转为缓存下载后播放")
		}
		entry, err := p.obtain(loadCtx, song, func(done, total int64) {
			if total <= 0 {
				return
			}
			pct := done * 100 / total
			p.setMessage(gen, fmt.Sprintf("2/4 下载音频 %d%% (%s/%s)", pct, humanBytes(done), humanBytes(total)))
		})
		if err != nil {
			p.fail(gen, err.Error())
			return
		}
		if entry.note != "" {
			p.setSwap(gen, entry.note)
		}
		if !cached {
			p.setMessage(gen, "3/4 解码音频")
		}

		file, err := prepareAudio(loadCtx, entry.path, entry.ext)
		if err != nil {
			p.fail(gen, err.Error())
			return
		}
		p.start(gen, file)
	}()
}

// tryStream 尝试流式播放歌曲；返回 true 表示已接管（成功开始或已报错），
// 返回 false 表示应回退到完整下载缓存路径。
func (p *Player) tryStream(gen int, ctx context.Context, song catalog.Song) bool {
	// 1. 内存环形缓存命中，直接读本地文件（没有等待，也支持精确 seek）。
	if entry, ok := p.ringGet(song.Key()); ok {
		file, err := prepareAudio(ctx, entry.path, entry.ext)
		if err == nil {
			if entry.note != "" {
				p.setSwap(gen, entry.note)
			}
			p.start(gen, file)
			return true
		}
	}

	url, ext, note, swapped, err := p.resolve(ctx, song)
	if err != nil {
		p.fail(gen, "解析播放地址失败: "+err.Error())
		return true
	}
	if note != "" {
		p.setSwap(gen, note)
	}
	playExt := song.Ext
	if swapped {
		playExt = ext
	}
	playExt = normalizeExt(playExt, url)

	// 2. 磁盘上已有完整缓存，直接本地文件播放。
	if p.cache != nil {
		if path, ok := p.cache.Lookup(song.Key(), playExt); ok {
			if file, perr := prepareAudio(ctx, path, playExt); perr == nil {
				p.ringPut(song.Key(), ringEntry{path: file.path, ext: file.kind, note: note, swapped: swapped})
				p.start(gen, file)
				return true
			}
		}
	}

	// 3. 直接流式播放：边下载、边解码、边写缓存。
	p.setMessage(gen, "流式播放 · 边下边播")
	src := newStreamSource(url, playExt, time.Duration(song.Duration)*time.Second, p.cache, song.Key())
	if err := src.open(0); err != nil {
		_ = src.Close()
		return false
	}
	if gen != p.currentGen() {
		_ = src.Close()
		return true
	}
	p.startStreamer(gen, src, src.format, src.kind)
	return true
}

func (p *Player) start(gen int, file audioFile) {
	streamer, format, err := decode(file.path, file.kind)
	if err != nil {
		p.fail(gen, err.Error())
		return
	}
	p.startStreamer(gen, streamer, format, file.kind)
}

func (p *Player) startStreamer(gen int, streamer beep.StreamSeekCloser, format beep.Format, kind string) {
	if gen != p.currentGen() {
		_ = streamer.Close()
		return
	}

	var chain beep.Streamer = streamer
	if format.SampleRate != speakerSampleRate {
		chain = beep.Resample(4, format.SampleRate, speakerSampleRate, chain)
	}
	ctrl := &beep.Ctrl{Streamer: chain}
	volume := p.Volume()
	vol := &effects.Volume{Streamer: ctrl, Base: 2, Volume: gain(volume), Silent: volume <= 0}
	// 旁路采样：放在音量与暂停控制之后，反映实际听到的音频能量。
	tap := &spectrumTap{Streamer: vol, an: newSpectrumAnalyzer(int(speakerSampleRate))}
	tail := &endWatcher{Streamer: tap, onEnd: func() { go p.finish(gen) }}

	speaker.Clear()
	speaker.Play(tail)

	p.mu.Lock()
	p.seeker, p.ctrl, p.vol, p.tap, p.tail = streamer, ctrl, vol, tap, tail
	p.rate = format.SampleRate
	p.total = streamer.Len()
	p.state = StatePlaying
	p.message = ""
	p.engine = strings.ToUpper(kind)
	p.mu.Unlock()
}

// Toggle 在播放与暂停之间切换。
func (p *Player) Toggle() {
	p.mu.RLock()
	ctrl, state := p.ctrl, p.state
	p.mu.RUnlock()
	if ctrl == nil {
		return
	}
	switch state {
	case StatePlaying:
		speaker.Lock()
		ctrl.Paused = true
		speaker.Unlock()
		p.setState(StatePaused)
	case StatePaused:
		speaker.Lock()
		ctrl.Paused = false
		speaker.Unlock()
		p.setState(StatePlaying)
	}
}

// Seek 相对当前位置跳转，delta 可正可负。
func (p *Player) Seek(delta time.Duration) {
	p.mu.RLock()
	seeker, tail, rate, total, state := p.seeker, p.tail, p.rate, p.total, p.state
	p.mu.RUnlock()
	if seeker == nil || tail == nil || rate == 0 {
		return
	}
	if state != StatePlaying && state != StatePaused {
		return
	}

	speaker.Lock()
	target := seeker.Position() + int(delta.Seconds()*float64(rate))
	if target < 0 {
		target = 0
	}
	if total > 0 && target > total-1 {
		target = total - 1
	}
	err := seeker.Seek(target)
	speaker.Unlock()
	if err != nil {
		return
	}
	// 清掉 mixer 中已缓冲的旧采样，再重新挂上同一条链（Clear/Play 自己持锁）。
	speaker.Clear()
	speaker.Play(tail)
}

// SeekTo 跳到绝对位置（鼠标点进度条时使用）。
func (p *Player) SeekTo(target time.Duration) {
	st := p.Status()
	if st.Duration <= 0 {
		return
	}
	if target < 0 {
		target = 0
	}
	if target > st.Duration {
		target = st.Duration
	}
	p.Seek(target - st.Position)
}

// SetVolume 设置音量（0~1）。
func (p *Player) SetVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	p.mu.Lock()
	p.volume = v
	vol := p.vol
	p.mu.Unlock()

	if vol != nil {
		speaker.Lock()
		vol.Volume = gain(v)
		vol.Silent = v <= 0
		speaker.Unlock()
	}
}

// Volume 返回当前音量。
func (p *Player) Volume() float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.volume
}

// Stop 停止播放并释放当前音频。
func (p *Player) Stop() {
	p.mu.Lock()
	seeker := p.seeker
	p.seeker, p.ctrl, p.vol, p.tap, p.tail = nil, nil, nil, nil, nil
	p.state = StateIdle
	p.song = nil
	p.message = ""
	p.swap = ""
	p.gen++
	p.mu.Unlock()

	speaker.Clear()

	if seeker != nil {
		_ = seeker.Close()
	}
}

// Close 释放音频设备，进程退出前调用。
func (p *Player) Close() {
	p.Stop()
	speaker.Close()
}

// Status 返回当前状态快照，UI 通过轮询它来刷新播放条。
func (p *Player) Status() Status {
	p.mu.RLock()
	st := Status{
		State:   p.state,
		Song:    p.song,
		Volume:  p.volume,
		Message: p.message,
		Engine:  p.engine,
		Swap:    p.swap,
	}
	seeker, rate, total := p.seeker, p.rate, p.total
	tap := p.tap
	p.mu.RUnlock()

	if rate > 0 && total > 0 {
		st.Duration = time.Duration(float64(total) / float64(rate) * float64(time.Second))
	}
	if tap != nil && (st.State == StatePlaying || st.State == StatePaused) {
		st.Spectrum = tap.an.Snapshot()
	}
	if seeker == nil || rate == 0 {
		return st
	}

	switch st.State {
	case StatePlaying, StatePaused:
		// 解码器位置与音频协程共享，读取时需要持有 speaker 锁。
		speaker.Lock()
		pos := seeker.Position()
		speaker.Unlock()
		st.Position = time.Duration(float64(pos) / float64(rate) * float64(time.Second))
	case StateFinished:
		st.Position = st.Duration
	}
	return st
}

func (p *Player) finish(gen int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen || p.state != StatePlaying {
		return
	}
	p.state = StateFinished
	p.tap = nil
}

func (p *Player) setMessage(gen int, msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen {
		return
	}
	p.message = msg
}

func (p *Player) setSwap(gen int, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen {
		return
	}
	p.swap = text
}

// resolve 取播放地址；解析器支持换源回退时，一并返回真实格式与换源说明。
func (p *Player) resolve(ctx context.Context, song catalog.Song) (url, ext, note string, swapped bool, err error) {
	if r, ok := p.resolver.(StreamResolver); ok {
		info, rerr := r.ResolveStream(ctx, song)
		if rerr != nil {
			return "", "", "", false, rerr
		}
		return info.URL, info.Ext, info.Note(), info.Swapped(), nil
	}
	url, err = p.resolver.StreamURL(ctx, song)
	return url, "", "", false, err
}

func (p *Player) fail(gen int, msg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen {
		return
	}
	p.state = StateError
	p.message = msg
}

func (p *Player) setState(state State) {
	p.mu.Lock()
	p.state = state
	p.mu.Unlock()
}

func (p *Player) newGen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gen++
	return p.gen
}

func (p *Player) currentGen() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.gen
}

// Preflight 提前初始化音频设备，尽早把错误暴露给界面。
func (p *Player) Preflight() error {
	err := ensureSpeaker()
	p.mu.Lock()
	if err != nil {
		p.audioErr = err.Error()
	} else {
		p.audioErr = ""
	}
	p.mu.Unlock()
	return err
}

// AudioError 返回启动时探测到的音频设备错误，正常时为空。
func (p *Player) AudioError() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.audioErr
}

// humanBytes 把字节数格式化成 1.2MB 这样的短文本。
func humanBytes(n int64) string {
	if n <= 0 {
		return "0B"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 3; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(n)/float64(div), "KMGT"[exp])
}

// gain 把线性音量转换为 effects.Volume 需要的指数增益。
func gain(volume float64) float64 {
	if volume <= 0 {
		return math.Log2(0.0001)
	}
	return math.Log2(volume)
}

// endWatcher 在音频流结束时触发回调。
// 注意：部分解码器（如 mp3）在最后一帧只返回不足请求长度的采样且 ok 仍为 true，
// beep.Mixer 见采样数不足会直接把流摘掉，之后再也不会回调到 ok=false；
// 所以「短读」也要按播放结束处理，否则这类歌永远停在「播放中」，不会自动切下一首。
type endWatcher struct {
	beep.Streamer
	once  sync.Once
	onEnd func()
}

func (w *endWatcher) Stream(samples [][2]float64) (int, bool) {
	n, ok := w.Streamer.Stream(samples)
	if !ok || n < len(samples) {
		w.once.Do(w.onEnd)
	}
	return n, ok
}
