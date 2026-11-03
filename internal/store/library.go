package store

import (
	"encoding/json"
	"fmt"
	"time"

	"music_demo/internal/catalog"
)

// Record 是历史记录/收藏表中的一行。
type Record struct {
	Song      catalog.Song
	PlayCount int       // 仅历史记录有效
	PlayedAt  time.Time // 仅历史记录有效
	CreatedAt time.Time // 仅收藏有效
}

// AddHistory 记录一次播放：同一首歌只保留一行，累加次数并刷新时间。
func (s *Store) AddHistory(song catalog.Song) error {
	payload, err := json.Marshal(song)
	if err != nil {
		return fmt.Errorf("序列化歌曲失败: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO history (song_key, source, source_name, song_id, title, artist, payload, play_count, last_played_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?)
		 ON CONFLICT(song_key) DO UPDATE SET
			payload = excluded.payload,
			play_count = history.play_count + 1,
			last_played_at = excluded.last_played_at`,
		song.Key(), song.SourceID, song.SourceName, song.ID, song.Title(), song.Singer(), string(payload), time.Now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("写入播放历史失败: %w", err)
	}
	return nil
}

// History 返回最近播放记录。
func (s *Store) History(limit int) ([]Record, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(
		`SELECT payload, play_count, last_played_at FROM history ORDER BY last_played_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("读取播放历史失败: %w", err)
	}
	defer rows.Close()

	var records []Record
	for rows.Next() {
		var (
			payload   string
			playCount int
			playedAt  int64
		)
		if err := rows.Scan(&payload, &playCount, &playedAt); err != nil {
			return nil, fmt.Errorf("解析播放历史失败: %w", err)
		}
		song, err := decodeSong(payload)
		if err != nil {
			continue
		}
		records = append(records, Record{
			Song:      song,
			PlayCount: playCount,
			PlayedAt:  time.Unix(playedAt, 0),
		})
	}
	return records, rows.Err()
}

// RemoveHistory 删除一条历史记录。
func (s *Store) RemoveHistory(key string) error {
	if _, err := s.db.Exec(`DELETE FROM history WHERE song_key = ?`, key); err != nil {
		return fmt.Errorf("删除历史记录失败: %w", err)
	}
	return nil
}

// ClearHistory 清空全部历史记录。
func (s *Store) ClearHistory() error {
	if _, err := s.db.Exec(`DELETE FROM history`); err != nil {
		return fmt.Errorf("清空历史记录失败: %w", err)
	}
	return nil
}

// ToggleFavorite 收藏/取消收藏，返回操作后是否处于收藏状态。
func (s *Store) ToggleFavorite(song catalog.Song) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM favorites WHERE song_key = ?`, song.Key())
	if err != nil {
		return false, fmt.Errorf("取消收藏失败: %w", err)
	}
	if affected, err := res.RowsAffected(); err == nil && affected > 0 {
		return false, nil
	}

	payload, err := json.Marshal(song)
	if err != nil {
		return false, fmt.Errorf("序列化歌曲失败: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO favorites (song_key, source, source_name, song_id, title, artist, payload, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(song_key) DO NOTHING`,
		song.Key(), song.SourceID, song.SourceName, song.ID, song.Title(), song.Singer(), string(payload), time.Now().Unix(),
	)
	if err != nil {
		return false, fmt.Errorf("写入收藏失败: %w", err)
	}
	return true, nil
}

// RemoveFavorite 取消收藏。
func (s *Store) RemoveFavorite(key string) error {
	if _, err := s.db.Exec(`DELETE FROM favorites WHERE song_key = ?`, key); err != nil {
		return fmt.Errorf("取消收藏失败: %w", err)
	}
	return nil
}

// Favorites 返回收藏列表（最近收藏在前）。
func (s *Store) Favorites() ([]Record, error) {
	rows, err := s.db.Query(`SELECT payload, created_at FROM favorites ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("读取收藏失败: %w", err)
	}
	defer rows.Close()

	var records []Record
	for rows.Next() {
		var (
			payload   string
			createdAt int64
		)
		if err := rows.Scan(&payload, &createdAt); err != nil {
			return nil, fmt.Errorf("解析收藏失败: %w", err)
		}
		song, err := decodeSong(payload)
		if err != nil {
			continue
		}
		records = append(records, Record{Song: song, CreatedAt: time.Unix(createdAt, 0)})
	}
	return records, rows.Err()
}

// FavoriteKeys 一次性载入收藏键集合，避免列表渲染时反复查库。
func (s *Store) FavoriteKeys() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT song_key FROM favorites`)
	if err != nil {
		return nil, fmt.Errorf("读取收藏失败: %w", err)
	}
	defer rows.Close()

	keys := make(map[string]bool)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("解析收藏失败: %w", err)
		}
		keys[key] = true
	}
	return keys, rows.Err()
}

func decodeSong(payload string) (catalog.Song, error) {
	var song catalog.Song
	if err := json.Unmarshal([]byte(payload), &song); err != nil {
		return catalog.Song{}, err
	}
	// 兼容旧数据：来源字段缺失时用 song_key 前缀兜底。
	if song.SourceID == "" && song.Source != "" {
		song.SourceID = song.Source
	}
	return song, nil
}
