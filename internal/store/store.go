// Package store 用 SQLite 保存播放历史、收藏与偏好设置。
package store

import (
	"database/sql"
	"fmt"
	"path/filepath"

	_ "modernc.org/sqlite" // 纯 Go 的 SQLite 驱动，无需 CGO
)

// schemaVersion 与 migrations 一一对应，升级时追加新版本即可。
const schemaVersion = 3

var migrations = []string{
	`CREATE TABLE IF NOT EXISTS history (
		song_key       TEXT PRIMARY KEY,
		source         TEXT NOT NULL,
		source_name    TEXT NOT NULL,
		song_id        TEXT NOT NULL,
		title          TEXT NOT NULL,
		artist         TEXT NOT NULL,
		payload        TEXT NOT NULL,
		play_count     INTEGER NOT NULL DEFAULT 1,
		last_played_at INTEGER NOT NULL
	);`,
	`CREATE INDEX IF NOT EXISTS idx_history_played ON history(last_played_at DESC);`,
	`CREATE TABLE IF NOT EXISTS favorites (
		song_key   TEXT PRIMARY KEY,
		source     TEXT NOT NULL,
		source_name TEXT NOT NULL,
		song_id    TEXT NOT NULL,
		title      TEXT NOT NULL,
		artist     TEXT NOT NULL,
		payload    TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);`,
	`CREATE INDEX IF NOT EXISTS idx_favorites_created ON favorites(created_at DESC);`,
	`CREATE TABLE IF NOT EXISTS settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);`,
	`CREATE TABLE IF NOT EXISTS search_history (
		keyword     TEXT PRIMARY KEY,
		searched_at INTEGER NOT NULL
	);`,
	`CREATE INDEX IF NOT EXISTS idx_search_history_searched ON search_history(searched_at DESC);`,
	`CREATE TABLE IF NOT EXISTS playlist_favorites (
		playlist_key TEXT PRIMARY KEY,
		source       TEXT NOT NULL,
		playlist_id  TEXT NOT NULL,
		payload      TEXT NOT NULL,
		created_at   INTEGER NOT NULL
	);`,
}

// Store 是 SQLite 存储的薄封装。
type Store struct {
	db   *sql.DB
	path string
}

// Open 打开（必要时创建）数据库并完成迁移。
func Open(path string) (*Store, error) {
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// modernc 驱动在并发写入时容易遇到锁竞争，单连接足够 TUI 使用。
	db.SetMaxOpenConns(1)

	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Path 返回数据库文件路径。
func (s *Store) Path() string { return s.path }

// Close 关闭数据库。
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("读取数据库版本失败: %w", err)
	}
	if version >= schemaVersion {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("开启迁移事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, stmt := range migrations {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("执行数据库迁移失败: %w", err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return fmt.Errorf("写入数据库版本失败: %w", err)
	}
	return tx.Commit()
}

// Setting 读取一个字符串配置，不存在时返回空字符串。
func (s *Store) Setting(key string) string {
	var value string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value); err != nil {
		return ""
	}
	return value
}

// SetSetting 写入一个字符串配置。
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	if err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	return nil
}
