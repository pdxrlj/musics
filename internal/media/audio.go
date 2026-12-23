package media

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/flac"
	"github.com/gopxl/beep/v2/mp3"
	"github.com/gopxl/beep/v2/vorbis"
	"github.com/gopxl/beep/v2/wav"
)

// audioFile 是可以直接交给解码器的本地音频。
type audioFile struct {
	path string
	kind string // mp3 / flac / wav / ogg
}

// prepareAudio 保证文件能被 beep 解码。beep 不支持 m4a/aac，
// 这类格式先转成 flac 缓存，之后才有完整的进度与 seek 能力。
func prepareAudio(ctx context.Context, path, ext string) (audioFile, error) {
	kind := normalizeExt(ext, path)
	// 部分平台（如咪咕）会把 mp3 标成 flac，只信扩展名会在解码时炸掉。
	if real := sniffKind(path); real != "" && real != kind {
		kind = real
	}
	if supportedExts[kind] {
		return audioFile{path: path, kind: kind}, nil
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return audioFile{}, fmt.Errorf("%s 格式需要 ffmpeg 转码播放，请先安装 ffmpeg 或切换到其它音乐源", strings.ToUpper(kind))
	}

	target := strings.TrimSuffix(path, filepath.Ext(path)) + ".flac"
	if info, err := os.Stat(target); err == nil && info.Size() > 0 {
		return audioFile{path: target, kind: "flac"}, nil
	}

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", path,
		"-vn", "-ac", "2",
		"-c:a", "flac",
		target,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(target)
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return audioFile{}, fmt.Errorf("%s 转码失败: %s", strings.ToUpper(kind), msg)
	}
	return audioFile{path: target, kind: "flac"}, nil
}

// sniffKind 按文件头识别真实格式，识别不出时返回空串。
func sniffKind(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()

	head := make([]byte, 12)
	n, err := io.ReadFull(file, head)
	if n < 4 && err != nil {
		return ""
	}
	return sniffKindBytes(head[:n])
}

// sniffKindBytes 按文件头字节识别真实格式，识别不出时返回空串。
func sniffKindBytes(head []byte) string {
	n := len(head)
	switch {
	case bytes.HasPrefix(head, []byte("fLaC")):
		return "flac"
	case bytes.HasPrefix(head, []byte("RIFF")):
		return "wav"
	case bytes.HasPrefix(head, []byte("OggS")):
		return "ogg"
	case n >= 8 && string(head[4:8]) == "ftyp":
		// MP4/M4A 容器：汽水音乐这类源给的就是 m4a，beep 不能直接解码。
		return "m4a"
	case bytes.HasPrefix(head, []byte("ID3")):
		return "mp3"
	case n >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0:
		// MPEG 音频帧同步字，mp3 / aac 都会命中，这里按 mp3 处理。
		return "mp3"
	}
	return ""
}

// decode 按格式打开本地文件，返回支持 seek 的流。
func decode(path, kind string) (beep.StreamSeekCloser, beep.Format, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, beep.Format{}, fmt.Errorf("打开音频文件失败: %w", err)
	}

	var (
		streamer beep.StreamSeekCloser
		format   beep.Format
		decErr   error
	)
	switch kind {
	case "mp3":
		streamer, format, decErr = mp3.Decode(file)
	case "flac":
		streamer, format, decErr = flac.Decode(file)
	case "wav":
		streamer, format, decErr = wav.Decode(file)
	case "ogg":
		streamer, format, decErr = vorbis.Decode(file)
	default:
		decErr = fmt.Errorf("不支持的音频格式: %s", kind)
	}
	if decErr != nil {
		file.Close()
		return nil, beep.Format{}, fmt.Errorf("解码音频失败: %w", decErr)
	}
	return &fileStreamer{StreamSeekCloser: streamer, file: file}, format, nil
}

// fileStreamer 在流关闭时一并关闭底层文件句柄。
type fileStreamer struct {
	beep.StreamSeekCloser
	file *os.File
}

func (s *fileStreamer) Close() error {
	err := s.StreamSeekCloser.Close()
	if closeErr := s.file.Close(); err == nil {
		err = closeErr
	}
	return err
}
