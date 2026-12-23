package store

import (
	"fmt"
	"strings"
	"time"
)

// searchHistoryLimit 是搜索历史最多保留的条数，超出后丢弃最旧的。
const searchHistoryLimit = 50

// AddSearchHistory 记录一次搜索关键词：已存在则把它移到最前，并裁剪到上限。
func (s *Store) AddSearchHistory(keyword string) error {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil
	}
	_, err := s.db.Exec(
		`INSERT INTO search_history (keyword, searched_at) VALUES (?, ?)
		 ON CONFLICT(keyword) DO UPDATE SET searched_at = excluded.searched_at`,
		keyword, time.Now().UnixNano(),
	)
	if err != nil {
		return fmt.Errorf("写入搜索历史失败: %w", err)
	}
	_, _ = s.db.Exec(
		`DELETE FROM search_history WHERE keyword NOT IN (
			SELECT keyword FROM search_history ORDER BY searched_at DESC LIMIT ?
		)`,
		searchHistoryLimit,
	)
	return nil
}

// SearchHistory 返回最近搜索关键词，最新的在最前。
func (s *Store) SearchHistory(limit int) ([]string, error) {
	if limit <= 0 {
		limit = searchHistoryLimit
	}
	rows, err := s.db.Query(
		`SELECT keyword FROM search_history ORDER BY searched_at DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("读取搜索历史失败: %w", err)
	}
	defer rows.Close()

	var keywords []string
	for rows.Next() {
		var keyword string
		if err := rows.Scan(&keyword); err != nil {
			return nil, fmt.Errorf("解析搜索历史失败: %w", err)
		}
		keywords = append(keywords, keyword)
	}
	return keywords, rows.Err()
}

// RemoveSearchHistory 删除一个搜索关键词。
func (s *Store) RemoveSearchHistory(keyword string) error {
	if _, err := s.db.Exec(`DELETE FROM search_history WHERE keyword = ?`, keyword); err != nil {
		return fmt.Errorf("删除搜索历史失败: %w", err)
	}
	return nil
}

// ClearSearchHistory 清空全部搜索历史。
func (s *Store) ClearSearchHistory() error {
	if _, err := s.db.Exec(`DELETE FROM search_history`); err != nil {
		return fmt.Errorf("清空搜索历史失败: %w", err)
	}
	return nil
}
