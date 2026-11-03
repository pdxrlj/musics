package catalog

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// Song 是 model.Song 加上来源信息后的歌曲，用于跨平台展示、持久化与播放。
type Song struct {
	model.Song
	SourceID    string `json:"source_id"`
	SourceName  string `json:"source_name"`
	SourceBadge string `json:"source_badge,omitempty"`
	Rank        int    `json:"rank,omitempty"` // 榜单名次，非榜单歌曲为 0
}

// wrap 把平台返回的 model.Song 包装成 Song，并补齐来源信息。
func wrap(src *Source, raw model.Song) Song {
	if strings.TrimSpace(raw.Source) == "" {
		raw.Source = src.ID
	}
	song := Song{Song: raw, SourceID: src.ID, SourceName: src.Name, SourceBadge: src.Badge}
	if rank, err := strconv.Atoi(raw.Extra["rank"]); err == nil {
		song.Rank = rank
	}
	return song
}

// Key 返回在本地库中唯一标识一首歌的键（同一平台同一 ID）。
func (s Song) Key() string {
	if id := strings.TrimSpace(s.ID); id != "" {
		return s.SourceID + ":" + id
	}
	// 少数来源不返回稳定 ID，退化为「歌名 + 歌手」。
	return fmt.Sprintf("%s:%s|%s", s.SourceID, s.Name, s.Artist)
}

// Title 返回歌名。
func (s Song) Title() string { return strings.TrimSpace(s.Name) }

// Singer 返回歌手，缺失时给出占位。
func (s Song) Singer() string {
	if artist := strings.TrimSpace(s.Artist); artist != "" {
		return artist
	}
	return "未知歌手"
}

// Length 返回时长。
func (s Song) Length() time.Duration { return time.Duration(s.Duration) * time.Second }

// DurationLabel 返回 mm:ss 形式的时长。
func (s Song) DurationLabel() string {
	if s.Duration <= 0 {
		return "--:--"
	}
	return fmt.Sprintf("%02d:%02d", s.Duration/60, s.Duration%60)
}

// QualityLabel 返回尽量简短的质量标记，例如 320k、flac。
func (s Song) QualityLabel() string {
	ext := strings.ToLower(strings.TrimSpace(s.Ext))
	switch {
	case ext == "flac" || ext == "ape" || ext == "wav":
		return strings.ToUpper(ext)
	case s.Bitrate > 0:
		return fmt.Sprintf("%dk", s.Bitrate)
	case ext != "":
		return strings.ToUpper(ext)
	}
	return ""
}

// Badge 返回列表右侧展示的短标签（如「酷狗」）。
func (s Song) Badge() string {
	if s.SourceBadge != "" {
		return s.SourceBadge
	}
	if s.SourceName != "" {
		return s.SourceName
	}
	return s.SourceID
}
