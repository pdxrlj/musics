package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/guohuiyuan/music-lib/model"
)

// PlaylistKey 返回歌单在本地收藏里的唯一键（平台 + 歌单 ID）。
func PlaylistKey(pl model.Playlist) string {
	return strings.TrimSpace(pl.Source) + ":" + strings.TrimSpace(pl.ID)
}

// PlaylistFavorite 是一条收藏歌单记录。
type PlaylistFavorite struct {
	Playlist  model.Playlist
	CreatedAt time.Time
}

// TogglePlaylistFavorite 收藏/取消收藏一个歌单，返回操作后是否处于收藏状态。
// 收藏的歌单会在推荐页歌单栏置顶显示。
func (s *Store) TogglePlaylistFavorite(pl model.Playlist) (bool, error) {
	if strings.TrimSpace(pl.ID) == "" {
		return false, fmt.Errorf("歌单缺少 ID")
	}
	key := PlaylistKey(pl)
	res, err := s.db.Exec(`DELETE FROM playlist_favorites WHERE playlist_key = ?`, key)
	if err != nil {
		return false, fmt.Errorf("取消收藏歌单失败: %w", err)
	}
	if affected, err := res.RowsAffected(); err == nil && affected > 0 {
		return false, nil
	}

	payload, err := json.Marshal(pl)
	if err != nil {
		return false, fmt.Errorf("序列化歌单失败: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO playlist_favorites (playlist_key, source, playlist_id, payload, created_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(playlist_key) DO NOTHING`,
		key, pl.Source, pl.ID, string(payload), time.Now().UnixNano(),
	)
	if err != nil {
		return false, fmt.Errorf("写入歌单收藏失败: %w", err)
	}
	return true, nil
}

// PlaylistFavorites 返回收藏的歌单，最近收藏的在前（即置顶顺序）。
func (s *Store) PlaylistFavorites() ([]model.Playlist, error) {
	rows, err := s.db.Query(`SELECT payload FROM playlist_favorites ORDER BY created_at DESC, playlist_key ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取歌单收藏失败: %w", err)
	}
	defer rows.Close()

	var out []model.Playlist
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, fmt.Errorf("解析歌单收藏失败: %w", err)
		}
		var pl model.Playlist
		if err := json.Unmarshal([]byte(payload), &pl); err != nil {
			continue
		}
		out = append(out, pl)
	}
	return out, rows.Err()
}
