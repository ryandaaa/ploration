package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"ploration/internal/model"
)

var (
	ErrInvalidInput = errors.New("store: invalid input")
	ErrNotFound     = errors.New("store: record not found")
)

type Store struct {
	db *sqlite.DB
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: empty database path", ErrInvalidInput)
	}
	if path != ":memory:" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("store: mkdir %s: %w", dir, err)
		}
	}
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{
		BusyTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	stmts := []sqlite.Statement{
		{SQL: `CREATE TABLE IF NOT EXISTS recents (
			path TEXT PRIMARY KEY,
			title TEXT NOT NULL DEFAULT '',
			media_type TEXT NOT NULL,
			position REAL NOT NULL DEFAULT 0,
			duration REAL NOT NULL DEFAULT 0,
			page INTEGER NOT NULL DEFAULT 0,
			total_pages INTEGER NOT NULL DEFAULT 0,
			chapter INTEGER NOT NULL DEFAULT 0,
			last_opened INTEGER NOT NULL DEFAULT 0,
			file_size INTEGER NOT NULL DEFAULT 0
		)`},
		{SQL: `CREATE INDEX IF NOT EXISTS idx_recents_last_opened ON recents(last_opened DESC)`},
		{SQL: `CREATE TABLE IF NOT EXISTS bookmarks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			file_path TEXT NOT NULL,
			media_type TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			page INTEGER NOT NULL DEFAULT 0,
			chapter INTEGER NOT NULL DEFAULT 0,
			position REAL NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL DEFAULT 0
		)`},
		{SQL: `CREATE INDEX IF NOT EXISTS idx_bookmarks_file ON bookmarks(file_path, created_at DESC)`},
		{SQL: `CREATE TABLE IF NOT EXISTS highlights (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			file_path TEXT NOT NULL,
			media_type TEXT NOT NULL,
			page INTEGER NOT NULL DEFAULT 0,
			chapter INTEGER NOT NULL DEFAULT 0,
			char_start INTEGER NOT NULL DEFAULT 0,
			char_len INTEGER NOT NULL DEFAULT 0,
			quote TEXT NOT NULL DEFAULT '',
			color TEXT NOT NULL DEFAULT 'yellow',
			note TEXT NOT NULL DEFAULT '',
			rects_json TEXT NOT NULL DEFAULT '[]',
			created_at INTEGER NOT NULL DEFAULT 0
		)`},
		{SQL: `CREATE INDEX IF NOT EXISTS idx_highlights_file ON highlights(file_path, page, chapter, char_start)`},
		{SQL: `CREATE TABLE IF NOT EXISTS notes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			file_path TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			page INTEGER NOT NULL DEFAULT 0,
			chapter INTEGER NOT NULL DEFAULT 0,
			position REAL NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL DEFAULT 0
		)`},
		{SQL: `CREATE INDEX IF NOT EXISTS idx_notes_file ON notes(file_path, updated_at DESC)`},
		{SQL: `CREATE TABLE IF NOT EXISTS queue (
			idx INTEGER PRIMARY KEY,
			path TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			artist TEXT NOT NULL DEFAULT '',
			album TEXT NOT NULL DEFAULT '',
			duration REAL NOT NULL DEFAULT 0
		)`},
		{SQL: `CREATE TABLE IF NOT EXISTS kv (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`},
	}
	_, err := s.db.Transaction(context.Background(), stmts)
	return err
}

func (s *Store) UpsertRecent(item model.RecentItem) error {
	if strings.TrimSpace(item.Path) == "" {
		return fmt.Errorf("%w: recent path is empty", ErrInvalidInput)
	}
	if item.Title == "" {
		item.Title = filepath.Base(item.Path)
	}
	if item.LastOpened == 0 {
		item.LastOpened = time.Now().Unix()
	}
	if info, err := os.Stat(item.Path); err == nil && !info.IsDir() {
		item.FileSize = info.Size()
	}
	_, err := s.db.Execute(context.Background(), `
		INSERT INTO recents (path, title, media_type, position, duration, page, total_pages, chapter, last_opened, file_size)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET
			title = excluded.title,
			media_type = excluded.media_type,
			position = CASE WHEN excluded.position > 0 THEN excluded.position ELSE recents.position END,
			duration = CASE WHEN excluded.duration > 0 THEN excluded.duration ELSE recents.duration END,
			page = CASE WHEN excluded.page > 0 THEN excluded.page ELSE recents.page END,
			total_pages = CASE WHEN excluded.total_pages > 0 THEN excluded.total_pages ELSE recents.total_pages END,
			chapter = CASE WHEN excluded.chapter > 0 THEN excluded.chapter ELSE recents.chapter END,
			last_opened = excluded.last_opened,
			file_size = CASE WHEN excluded.file_size > 0 THEN excluded.file_size ELSE recents.file_size END
	`, item.Path, item.Title, string(item.MediaType), item.Position, item.Duration,
		item.Page, item.TotalPages, item.Chapter, item.LastOpened, item.FileSize)
	return err
}

func (s *Store) UpdateProgress(path string, position, duration float64, page, totalPages, chapter int) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("%w: path is empty", ErrInvalidInput)
	}
	_, err := s.db.Execute(context.Background(), `
		UPDATE recents
		SET position = ?, duration = ?, page = ?, total_pages = ?, chapter = ?, last_opened = ?
		WHERE path = ?
	`, position, duration, page, totalPages, chapter, time.Now().Unix(), path)
	return err
}

func (s *Store) GetRecent(path string) (model.RecentItem, bool, error) {
	rows, err := s.db.Query(context.Background(), `
		SELECT path, title, media_type, position, duration, page, total_pages, chapter, last_opened, file_size
		FROM recents WHERE path = ?
	`, path)
	if err != nil {
		return model.RecentItem{}, false, err
	}
	if len(rows.Values) == 0 {
		return model.RecentItem{}, false, nil
	}
	return scanRecent(rows.Values[0]), true, nil
}

func (s *Store) ListRecents(filter model.MediaType, query string, limit int) ([]model.RecentItem, error) {
	if limit <= 0 {
		limit = 200
	}
	var args []any
	var where []string
	if filter != "" {
		where = append(where, "media_type = ?")
		args = append(args, string(filter))
	}
	if q := strings.TrimSpace(query); q != "" {
		where = append(where, "(LOWER(title) LIKE ? OR LOWER(path) LIKE ?)")
		pat := "%" + strings.ToLower(q) + "%"
		args = append(args, pat, pat)
	}
	sql := `SELECT path, title, media_type, position, duration, page, total_pages, chapter, last_opened, file_size FROM recents`
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}
	sql += " ORDER BY last_opened DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.Query(context.Background(), sql, args...)
	if err != nil {
		return nil, err
	}
	out := make([]model.RecentItem, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, scanRecent(row))
	}
	return out, nil
}

func (s *Store) RemoveRecent(path string) error {
	_, err := s.db.Execute(context.Background(), `DELETE FROM recents WHERE path = ?`, path)
	return err
}

func (s *Store) AddBookmark(b model.Bookmark) (int64, error) {
	if strings.TrimSpace(b.FilePath) == "" {
		return 0, fmt.Errorf("%w: bookmark file_path is empty", ErrInvalidInput)
	}
	if b.CreatedAt == 0 {
		b.CreatedAt = time.Now().Unix()
	}
	res, err := s.db.Execute(context.Background(), `
		INSERT INTO bookmarks (file_path, media_type, title, page, chapter, position, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, b.FilePath, string(b.MediaType), b.Title, b.Page, b.Chapter, b.Position, b.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertID, nil
}

func (s *Store) ListBookmarks(filePath string) ([]model.Bookmark, error) {
	rows, err := s.db.Query(context.Background(), `
		SELECT id, file_path, media_type, title, page, chapter, position, created_at
		FROM bookmarks WHERE file_path = ? ORDER BY page ASC, chapter ASC, position ASC, created_at DESC
	`, filePath)
	if err != nil {
		return nil, err
	}
	return scanBookmarks(rows.Values), nil
}

// ListRecentBookmarks returns the most recently created bookmarks across all files.
func (s *Store) ListRecentBookmarks(limit int) ([]model.Bookmark, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(context.Background(), `
		SELECT id, file_path, media_type, title, page, chapter, position, created_at
		FROM bookmarks ORDER BY created_at DESC, id DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	return scanBookmarks(rows.Values), nil
}

func scanBookmarks(vals [][]any) []model.Bookmark {
	out := make([]model.Bookmark, 0, len(vals))
	for _, r := range vals {
		out = append(out, model.Bookmark{
			ID:        asInt64(r[0]),
			FilePath:  asString(r[1]),
			MediaType: model.MediaType(asString(r[2])),
			Title:     asString(r[3]),
			Page:      int(asInt64(r[4])),
			Chapter:   int(asInt64(r[5])),
			Position:  asFloat64(r[6]),
			CreatedAt: asInt64(r[7]),
		})
	}
	return out
}

func (s *Store) DeleteBookmark(id int64) error {
	res, err := s.db.Execute(context.Background(), `DELETE FROM bookmarks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AddHighlight(h model.Highlight) (int64, error) {
	if strings.TrimSpace(h.FilePath) == "" {
		return 0, fmt.Errorf("%w: highlight file_path is empty", ErrInvalidInput)
	}
	if h.Color == "" {
		h.Color = "yellow"
	}
	if h.CreatedAt == 0 {
		h.CreatedAt = time.Now().Unix()
	}
	rectsJSON, err := json.Marshal(h.Rects)
	if err != nil {
		rectsJSON = []byte("[]")
	}
	res, err := s.db.Execute(context.Background(), `
		INSERT INTO highlights (file_path, media_type, page, chapter, char_start, char_len, quote, color, note, rects_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, h.FilePath, string(h.MediaType), h.Page, h.Chapter, h.CharStart, h.CharLen,
		h.Quote, h.Color, h.Note, string(rectsJSON), h.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertID, nil
}

func (s *Store) UpdateHighlightNote(id int64, color, note string) error {
	if color == "" {
		color = "yellow"
	}
	res, err := s.db.Execute(context.Background(), `
		UPDATE highlights SET color = ?, note = ? WHERE id = ?
	`, color, note, id)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListHighlights(filePath string) ([]model.Highlight, error) {
	rows, err := s.db.Query(context.Background(), `
		SELECT id, file_path, media_type, page, chapter, char_start, char_len, quote, color, note, rects_json, created_at
		FROM highlights WHERE file_path = ? ORDER BY page ASC, chapter ASC, char_start ASC, id ASC
	`, filePath)
	if err != nil {
		return nil, err
	}
	out := make([]model.Highlight, 0, len(rows.Values))
	for _, r := range rows.Values {
		var rects []model.HighlightRect
		_ = json.Unmarshal([]byte(asString(r[10])), &rects)
		out = append(out, model.Highlight{
			ID:        asInt64(r[0]),
			FilePath:  asString(r[1]),
			MediaType: model.MediaType(asString(r[2])),
			Page:      int(asInt64(r[3])),
			Chapter:   int(asInt64(r[4])),
			CharStart: int(asInt64(r[5])),
			CharLen:   int(asInt64(r[6])),
			Quote:     asString(r[7]),
			Color:     asString(r[8]),
			Note:      asString(r[9]),
			Rects:     rects,
			CreatedAt: asInt64(r[11]),
		})
	}
	return out, nil
}

func (s *Store) DeleteHighlight(id int64) error {
	res, err := s.db.Execute(context.Background(), `DELETE FROM highlights WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SaveNote(n model.Note) (int64, error) {
	if strings.TrimSpace(n.FilePath) == "" {
		return 0, fmt.Errorf("%w: note file_path is empty", ErrInvalidInput)
	}
	now := time.Now().Unix()
	if n.ID > 0 {
		res, err := s.db.Execute(context.Background(), `
			UPDATE notes SET title = ?, body = ?, page = ?, chapter = ?, position = ?, updated_at = ?
			WHERE id = ?
		`, n.Title, n.Body, n.Page, n.Chapter, n.Position, now, n.ID)
		if err != nil {
			return 0, err
		}
		if res.Changes == 0 {
			return 0, ErrNotFound
		}
		return n.ID, nil
	}
	if n.CreatedAt == 0 {
		n.CreatedAt = now
	}
	res, err := s.db.Execute(context.Background(), `
		INSERT INTO notes (file_path, title, body, page, chapter, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, n.FilePath, n.Title, n.Body, n.Page, n.Chapter, n.Position, n.CreatedAt, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertID, nil
}

func (s *Store) ListNotes(filePath string) ([]model.Note, error) {
	rows, err := s.db.Query(context.Background(), `
		SELECT id, file_path, title, body, page, chapter, position, created_at, updated_at
		FROM notes WHERE file_path = ? ORDER BY updated_at DESC, id DESC
	`, filePath)
	if err != nil {
		return nil, err
	}
	return scanNotes(rows.Values), nil
}

// ListRecentNotes returns the most recently updated notes across all files.
func (s *Store) ListRecentNotes(limit int) ([]model.Note, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(context.Background(), `
		SELECT id, file_path, title, body, page, chapter, position, created_at, updated_at
		FROM notes ORDER BY updated_at DESC, id DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	return scanNotes(rows.Values), nil
}

func scanNotes(vals [][]any) []model.Note {
	out := make([]model.Note, 0, len(vals))
	for _, r := range vals {
		out = append(out, model.Note{
			ID:        asInt64(r[0]),
			FilePath:  asString(r[1]),
			Title:     asString(r[2]),
			Body:      asString(r[3]),
			Page:      int(asInt64(r[4])),
			Chapter:   int(asInt64(r[5])),
			Position:  asFloat64(r[6]),
			CreatedAt: asInt64(r[7]),
			UpdatedAt: asInt64(r[8]),
		})
	}
	return out
}

func (s *Store) DeleteNote(id int64) error {
	res, err := s.db.Execute(context.Background(), `DELETE FROM notes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if res.Changes == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SaveQueue(items []model.QueueItem) error {
	stmts := make([]sqlite.Statement, 0, len(items)+1)
	stmts = append(stmts, sqlite.Statement{SQL: `DELETE FROM queue`})
	for i, it := range items {
		stmts = append(stmts, sqlite.Statement{
			SQL:  `INSERT INTO queue (idx, path, title, artist, album, duration) VALUES (?, ?, ?, ?, ?, ?)`,
			Args: []any{i, it.Path, it.Title, it.Artist, it.Album, it.Duration},
		})
	}
	_, err := s.db.Transaction(context.Background(), stmts)
	return err
}

func (s *Store) LoadQueue() ([]model.QueueItem, error) {
	rows, err := s.db.Query(context.Background(), `
		SELECT path, title, artist, album, duration FROM queue ORDER BY idx ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]model.QueueItem, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, model.QueueItem{
			Path:     asString(r[0]),
			Title:    asString(r[1]),
			Artist:   asString(r[2]),
			Album:    asString(r[3]),
			Duration: asFloat64(r[4]),
		})
	}
	return out, nil
}

func (s *Store) SaveSettings(cfg model.AppSettings) error {
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(context.Background(), `
		INSERT INTO kv (key, value) VALUES ('settings', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, string(b))
	return err
}

func (s *Store) LoadSettings() (model.AppSettings, error) {
	cfg := model.DefaultSettings()
	rows, err := s.db.Query(context.Background(), `SELECT value FROM kv WHERE key = 'settings'`)
	if err != nil {
		return cfg, err
	}
	if len(rows.Values) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(asString(rows.Values[0][0])), &cfg); err != nil {
		return model.DefaultSettings(), nil
	}
	if cfg.ReaderFontSize <= 0 {
		cfg.ReaderFontSize = 16
	}
	if cfg.SidebarWidth <= 0 {
		cfg.SidebarWidth = 250
	}
	if cfg.RightWidth <= 0 {
		cfg.RightWidth = 320
	}
	if cfg.Wash == "" {
		cfg.Wash = "paper"
	}
	if cfg.ExplorerView == "" {
		cfg.ExplorerView = "details"
	}
	cfg.SuiteMode = model.ParseSuiteMode(string(cfg.SuiteMode))
	if cfg.VideoVolume < 0 {
		cfg.VideoVolume = 0
	} else if cfg.VideoVolume > 1.5 {
		cfg.VideoVolume = 1.5
	}
	if cfg.UIZoom <= 0 {
		cfg.UIZoom = 1.0
	} else if cfg.UIZoom < 0.75 {
		cfg.UIZoom = 0.75
	} else if cfg.UIZoom > 2.5 {
		cfg.UIZoom = 2.5
	}
	return cfg, nil
}

func (s *Store) SavePinnedFolders(paths []string) error {
	data, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(context.Background(), `
		INSERT INTO kv (key, value) VALUES ('pinned_folders', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, string(data))
	return err
}

func (s *Store) LoadPinnedFolders() ([]string, error) {
	rows, err := s.db.Query(context.Background(), `SELECT value FROM kv WHERE key = 'pinned_folders'`)
	if err != nil {
		return nil, err
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(asString(rows.Values[0][0])), &out); err != nil {
		return nil, nil
	}
	return out, nil
}

func scanRecent(r []any) model.RecentItem {
	p := asString(r[0])
	_, err := os.Stat(p)
	return model.RecentItem{
		Path:       p,
		Title:      asString(r[1]),
		MediaType:  model.MediaType(asString(r[2])),
		Position:   asFloat64(r[3]),
		Duration:   asFloat64(r[4]),
		Page:       int(asInt64(r[5])),
		TotalPages: int(asInt64(r[6])),
		Chapter:    int(asInt64(r[7])),
		LastOpened: asInt64(r[8]),
		FileSize:   asInt64(r[9]),
		Missing:    err != nil,
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func asFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	default:
		return 0
	}
}
