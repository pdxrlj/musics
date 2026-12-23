package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/flac"
	"github.com/gopxl/beep/v2/mp3"
	"github.com/gopxl/beep/v2/vorbis"
	"github.com/gopxl/beep/v2/wav"
)

// errStreamUnsupported 表示当前格式无法直接流式解码（如 m4a 需要 ffmpeg 转码），
// 调用方应回退到完整下载缓存后再播放的路径。
var errStreamUnsupported = fmt.Errorf("流式播放不支持该格式")

// streamAudioClient 用于流式读取音频，不设置总超时；停止播放时会关闭响应体。
var streamAudioClient = &http.Client{}

// streamSource 实现 beep.StreamSeekCloser：边下载边解码，读到的数据同时写入缓存临时文件，
// 完整播完后替换为正式缓存文件。Seek 会重新打开流并快进跳过目标采样。
type streamSource struct {
	ctx    context.Context
	cancel context.CancelFunc

	url         string
	fallbackExt string
	duration    time.Duration
	cache       *Cache
	cacheKey    string
	finalPath   string

	body        io.ReadCloser
	cacheReader *cacheTeeReader
	decoder     beep.StreamSeekCloser
	format      beep.Format
	kind        string
	total       int
	pos         int
	closed      bool
}

func newStreamSource(url, ext string, duration time.Duration, cache *Cache, key string) *streamSource {
	s := &streamSource{
		url:         url,
		fallbackExt: ext,
		duration:    duration,
		cache:       cache,
		cacheKey:    key,
	}
	if cache != nil && key != "" {
		s.finalPath = cache.PathForKey(key, ext)
	}
	return s
}

// open 发起 HTTP 流式请求并初始化解码器；skip>0 时解码丢弃前 skip 个采样用于定位。
func (s *streamSource) open(skip int) error {
	_ = s.closeCurrent()
	if s.ctx == nil {
		s.ctx, s.cancel = context.WithCancel(context.Background())
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return fmt.Errorf("构建流式请求失败: %w", err)
	}
	for key, value := range audioHeaders(s.url) {
		req.Header.Set(key, value)
	}
	resp, err := streamAudioClient.Do(req)
	if err != nil {
		return fmt.Errorf("流式请求失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return fmt.Errorf("流式播放失败: HTTP %d", resp.StatusCode)
	}
	s.body = resp.Body

	var reader io.ReadCloser = resp.Body
	if s.finalPath != "" {
		tmp := s.finalPath + ".part"
		_ = os.Remove(tmp)
		if file, ferr := os.Create(tmp); ferr == nil {
			tee := &cacheTeeReader{
				rc:       resp.Body,
				file:     file,
				tmp:      tmp,
				final:    s.finalPath,
				expected: resp.ContentLength,
			}
			s.cacheReader = tee
			reader = tee
		}
	}

	peek := newPeekReadCloser(reader, 16)
	head, _ := peek.Peek()
	kind := sniffKindBytes(head)
	if kind == "" {
		kind = normalizeExt(s.fallbackExt, s.url)
	}
	if !supportedExts[kind] {
		_ = peek.Close()
		_ = s.closeCurrent()
		return errStreamUnsupported
	}

	decoder, format, derr := decodeStreamReader(kind, peek)
	if derr != nil {
		_ = peek.Close()
		_ = s.closeCurrent()
		return fmt.Errorf("流式解码失败: %w", derr)
	}
	s.decoder = decoder
	s.format = format
	s.kind = kind

	if s.total <= 0 {
		if l := decoder.Len(); l > 0 {
			s.total = l
		} else if s.duration > 0 {
			s.total = int(s.duration.Seconds() * float64(format.SampleRate))
		}
	}
	if s.total > 0 && skip > s.total {
		skip = s.total
	}
	s.pos = 0
	if skip > 0 {
		buf := make([][2]float64, 4096)
		skipped := 0
		for skipped < skip {
			want := skip - skipped
			if want > len(buf) {
				want = len(buf)
			}
			n, ok := decoder.Stream(buf[:want])
			skipped += n
			if n == 0 || !ok {
				break
			}
		}
		s.pos = skipped
	}
	return nil
}

func decodeStreamReader(kind string, r io.ReadCloser) (beep.StreamSeekCloser, beep.Format, error) {
	switch kind {
	case "mp3":
		return mp3.Decode(r)
	case "flac":
		return flac.Decode(r)
	case "wav":
		return wav.Decode(r)
	case "ogg":
		return vorbis.Decode(r)
	default:
		return nil, beep.Format{}, errStreamUnsupported
	}
}

func (s *streamSource) Stream(samples [][2]float64) (int, bool) {
	if s.decoder == nil {
		return 0, false
	}
	n, ok := s.decoder.Stream(samples)
	s.pos += n
	return n, ok
}

func (s *streamSource) Err() error {
	if s.decoder == nil {
		return nil
	}
	return s.decoder.Err()
}

func (s *streamSource) Len() int { return s.total }

func (s *streamSource) Position() int { return s.pos }

// Seek 通过重新打开流并快进丢弃采样定位，兼容所有流式解码格式。
func (s *streamSource) Seek(p int) error {
	if p < 0 {
		p = 0
	}
	if s.total > 0 && p > s.total {
		p = s.total
	}
	return s.open(p)
}

func (s *streamSource) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	return s.closeCurrent()
}

func (s *streamSource) closeCurrent() error {
	var firstErr error
	if s.decoder != nil {
		if err := s.decoder.Close(); err != nil {
			firstErr = err
		}
		s.decoder = nil
	}
	if s.cacheReader != nil {
		_ = s.cacheReader.Close()
		s.cacheReader = nil
	}
	if s.body != nil {
		_ = s.body.Close()
		s.body = nil
	}
	return firstErr
}

// peekReadCloser 先缓存少量头部字节用于格式探测，再把完整数据交给解码器。
type peekReadCloser struct {
	rc   io.ReadCloser
	need int
	buf  []byte
	off  int
	done bool
	err  error
}

func newPeekReadCloser(rc io.ReadCloser, need int) *peekReadCloser {
	return &peekReadCloser{rc: rc, need: need}
}

func (p *peekReadCloser) Peek() ([]byte, error) {
	if p.done {
		return p.buf, p.err
	}
	p.done = true
	tmp := make([]byte, p.need)
	n, err := io.ReadFull(p.rc, tmp)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		p.err = err
	}
	p.buf = tmp[:n]
	return p.buf, nil
}

func (p *peekReadCloser) Read(dst []byte) (int, error) {
	if !p.done {
		_, _ = p.Peek()
	}
	if p.off < len(p.buf) {
		n := copy(dst, p.buf[p.off:])
		p.off += n
		return n, nil
	}
	if p.err != nil {
		err := p.err
		p.err = nil
		return 0, err
	}
	return p.rc.Read(dst)
}

func (p *peekReadCloser) Close() error {
	return p.rc.Close()
}

// cacheTeeReader 在读取流式音频时把字节顺序写入临时缓存文件；
// 读到 EOF（或关闭时字节数与 Content-Length 一致）后原子重命名为正式缓存。
type cacheTeeReader struct {
	rc       io.ReadCloser
	file     *os.File
	tmp      string
	final    string
	expected int64

	mu       sync.Mutex
	complete bool
	closed   bool
}

func (r *cacheTeeReader) Read(p []byte) (int, error) {
	n, err := r.rc.Read(p)
	r.mu.Lock()
	if n > 0 && r.file != nil {
		if _, werr := r.file.Write(p[:n]); werr != nil {
			_ = r.file.Close()
			r.file = nil
			_ = os.Remove(r.tmp)
		}
	}
	if err == io.EOF {
		r.finishLocked(true)
	}
	r.mu.Unlock()
	return n, err
}

func (r *cacheTeeReader) Close() error {
	err := r.rc.Close()
	r.mu.Lock()
	r.finishLocked(false)
	r.mu.Unlock()
	return err
}

func (r *cacheTeeReader) finishLocked(complete bool) {
	if r.closed {
		return
	}
	r.closed = true
	if r.file == nil {
		r.complete = r.complete || complete
		return
	}
	size := int64(0)
	if info, err := r.file.Stat(); err == nil {
		size = info.Size()
	}
	_ = r.file.Close()
	r.file = nil
	if !complete && r.expected > 0 && size == r.expected {
		complete = true
	}
	if complete {
		if err := os.Rename(r.tmp, r.final); err == nil {
			r.complete = true
			return
		}
	}
	_ = os.Remove(r.tmp)
}
