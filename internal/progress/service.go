package progress

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
)

// HookDispatcher dispatches lifecycle events to loaded backend plugins.
type HookDispatcher interface {
	DispatchHook(hook string, params any) ([]byte, error)
}

// ProgressItem pairs a media item with a user's watch progress state.
type ProgressItem struct {
	MediaItem media.MediaItem `json:"media"`
	Position  float64         `json:"position"`
	Duration  float64         `json:"duration"`
	Completed bool            `json:"completed"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Service manages per-user watch progress, history, and next-episode resolution.
type Service struct {
	db    *database.DB
	hooks HookDispatcher
}

// NewService creates a progress Service. hooks may be nil.
func NewService(db *database.DB, hooks HookDispatcher) *Service {
	return &Service{
		db:    db,
		hooks: hooks,
	}
}

// SaveProgress persists a user's playback position for mediaID, marks completion
// at >= 90% of duration, and dispatches playback.finish when newly completed.
func (s *Service) SaveProgress(userID, mediaID string, position, duration float64) error {
	if userID == "" || mediaID == "" {
		return fmt.Errorf("userID and mediaID are required")
	}
	if position < 0 {
		position = 0
	}

	var storedDuration float64
	if err := s.db.QueryRow(`SELECT duration FROM media_items WHERE id = ?`, mediaID).Scan(&storedDuration); err != nil {
		return err
	}
	if duration <= 0 && storedDuration > 0 {
		duration = storedDuration
	}

	completed := duration > 0 && position >= 0.9*duration

	var wasCompleted bool
	err := s.db.QueryRow(
		`SELECT completed FROM watch_progress WHERE user_id = ? AND media_id = ?`,
		userID, mediaID,
	).Scan(&wasCompleted)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("query existing progress: %w", err)
	}

	now := time.Now().UTC()
	if _, err := s.db.Exec(`
		INSERT INTO watch_progress (user_id, media_id, position, duration, completed, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, media_id) DO UPDATE SET
			position = excluded.position,
			duration = CASE WHEN excluded.duration > 0 THEN excluded.duration ELSE watch_progress.duration END,
			completed = excluded.completed,
			updated_at = excluded.updated_at
	`, userID, mediaID, position, duration, completed, now); err != nil {
		return fmt.Errorf("upsert watch_progress: %w", err)
	}

	if duration > 0 && storedDuration == 0 {
		_, _ = s.db.Exec(`UPDATE media_items SET duration = ? WHERE id = ? AND duration = 0`, duration, mediaID)
	}

	if s.hooks != nil && !wasCompleted && completed {
		if _, hookErr := s.hooks.DispatchHook("playback.finish", map[string]any{
			"user_id":  userID,
			"media_id": mediaID,
			"position": position,
			"duration": duration,
		}); hookErr != nil {
			log.Printf("plugin hook playback.finish failed: %v", hookErr)
		}
	}

	return nil
}

// DispatchPlaybackStart notifies plugins when playback begins.
func (s *Service) DispatchPlaybackStart(userID, mediaID string) {
	if s.hooks == nil {
		return
	}
	if _, err := s.hooks.DispatchHook("playback.start", map[string]any{
		"user_id":  userID,
		"media_id": mediaID,
	}); err != nil {
		log.Printf("plugin hook playback.start failed: %v", err)
	}
}

// GetProgress retrieves the saved progress for a user and media item, or nil if none.
func (s *Service) GetProgress(userID, mediaID string) (*ProgressItem, error) {
	row := s.db.QueryRow(`
		SELECT m.id, m.library_id, m.parent_id, m.type, m.title, m.relative_path, m.file_size, m.mtime,
		       m.duration, m.year, m.season_number, m.episode_number, m.artwork_path, m.created_at, m.updated_at,
		       wp.position, wp.duration, wp.completed, wp.updated_at
		FROM watch_progress wp
		JOIN media_items m ON m.id = wp.media_id
		WHERE wp.user_id = ? AND wp.media_id = ?
	`, userID, mediaID)

	item, err := scanProgressItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// GetContinueWatching returns incomplete items watched past 10 seconds, newest first.
func (s *Service) GetContinueWatching(userID string, limit int) ([]ProgressItem, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`
		SELECT m.id, m.library_id, m.parent_id, m.type, m.title, m.relative_path, m.file_size, m.mtime,
		       m.duration, m.year, m.season_number, m.episode_number, m.artwork_path, m.created_at, m.updated_at,
		       wp.position, wp.duration, wp.completed, wp.updated_at
		FROM watch_progress wp
		JOIN media_items m ON m.id = wp.media_id
		WHERE wp.user_id = ? AND wp.completed = 0 AND wp.position > 10
		ORDER BY wp.updated_at DESC
		LIMIT ?
	`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("query continue watching: %w", err)
	}
	defer rows.Close()

	items := make([]ProgressItem, 0)
	for rows.Next() {
		item, err := scanProgressItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetHistory returns the user's recent watch history (both incomplete and completed).
func (s *Service) GetHistory(userID string, limit int) ([]ProgressItem, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT m.id, m.library_id, m.parent_id, m.type, m.title, m.relative_path, m.file_size, m.mtime,
		       m.duration, m.year, m.season_number, m.episode_number, m.artwork_path, m.created_at, m.updated_at,
		       wp.position, wp.duration, wp.completed, wp.updated_at
		FROM watch_progress wp
		JOIN media_items m ON m.id = wp.media_id
		WHERE wp.user_id = ?
		ORDER BY wp.updated_at DESC
		LIMIT ?
	`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("query watch history: %w", err)
	}
	defer rows.Close()

	items := make([]ProgressItem, 0)
	for rows.Next() {
		item, err := scanProgressItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetRecentlyAdded returns recently discovered movies, series, and general videos.
func (s *Service) GetRecentlyAdded(_ string, limit int) ([]media.MediaItem, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`
		SELECT id, library_id, parent_id, type, title, relative_path, file_size, mtime,
		       duration, year, season_number, episode_number, artwork_path, created_at, updated_at
		FROM media_items
		WHERE type IN ('movie', 'series', 'video')
		ORDER BY created_at DESC, title COLLATE NOCASE ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("query recently added: %w", err)
	}
	defer rows.Close()

	items := make([]media.MediaItem, 0)
	for rows.Next() {
		item, err := scanMediaRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetNextEpisode resolves the next numerical episode within the same series,
// crossing seasons when needed, or returns nil for non-episodes and series finales.
func (s *Service) GetNextEpisode(mediaID string) (*media.MediaItem, error) {
	var itemType, parentID string
	var seasonNum, episodeNum int
	err := s.db.QueryRow(
		`SELECT type, parent_id, season_number, episode_number FROM media_items WHERE id = ?`,
		mediaID,
	).Scan(&itemType, &parentID, &seasonNum, &episodeNum)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup current episode: %w", err)
	}
	if media.MediaType(itemType) != media.TypeEpisode || parentID == "" {
		return nil, nil
	}

	var parentType, grandParentID string
	err = s.db.QueryRow(
		`SELECT type, parent_id FROM media_items WHERE id = ?`,
		parentID,
	).Scan(&parentType, &grandParentID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup episode parent: %w", err)
	}

	var seriesID string
	switch media.MediaType(parentType) {
	case media.TypeSeason:
		seriesID = grandParentID
	case media.TypeSeries:
		seriesID = parentID
	default:
		return nil, nil
	}
	if seriesID == "" {
		return nil, nil
	}

	// 1. Next episode in same season.
	row := s.db.QueryRow(`
		SELECT id, library_id, parent_id, type, title, relative_path, file_size, mtime,
		       duration, year, season_number, episode_number, artwork_path, created_at, updated_at
		FROM media_items
		WHERE type = 'episode'
		  AND (parent_id = ? OR parent_id IN (SELECT id FROM media_items WHERE parent_id = ? AND type = 'season'))
		  AND season_number = ? AND episode_number > ?
		ORDER BY episode_number ASC, title COLLATE NOCASE ASC
		LIMIT 1
	`, seriesID, seriesID, seasonNum, episodeNum)
	next, err := scanMediaRow(row)
	if err == nil {
		return &next, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("query next episode in season: %w", err)
	}

	// 2. First episode of next season in same series.
	row = s.db.QueryRow(`
		SELECT id, library_id, parent_id, type, title, relative_path, file_size, mtime,
		       duration, year, season_number, episode_number, artwork_path, created_at, updated_at
		FROM media_items
		WHERE type = 'episode'
		  AND (parent_id = ? OR parent_id IN (SELECT id FROM media_items WHERE parent_id = ? AND type = 'season'))
		  AND season_number > ?
		ORDER BY season_number ASC, episode_number ASC, title COLLATE NOCASE ASC
		LIMIT 1
	`, seriesID, seriesID, seasonNum)
	next, err = scanMediaRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query next season episode: %w", err)
	}
	return &next, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMediaRow(r rowScanner) (media.MediaItem, error) {
	var item media.MediaItem
	var typ string
	err := r.Scan(
		&item.ID, &item.LibraryID, &item.ParentID, &typ, &item.Title,
		&item.RelativePath, &item.FileSize, &item.MTime, &item.Duration,
		&item.Year, &item.SeasonNumber, &item.EpisodeNumber, &item.ArtworkPath,
		&item.CreatedAt, &item.UpdatedAt,
	)
	item.Type = media.MediaType(typ)
	return item, err
}

func scanProgressItem(r rowScanner) (ProgressItem, error) {
	var p ProgressItem
	var typ string
	err := r.Scan(
		&p.MediaItem.ID, &p.MediaItem.LibraryID, &p.MediaItem.ParentID, &typ, &p.MediaItem.Title,
		&p.MediaItem.RelativePath, &p.MediaItem.FileSize, &p.MediaItem.MTime, &p.MediaItem.Duration,
		&p.MediaItem.Year, &p.MediaItem.SeasonNumber, &p.MediaItem.EpisodeNumber, &p.MediaItem.ArtworkPath,
		&p.MediaItem.CreatedAt, &p.MediaItem.UpdatedAt,
		&p.Position, &p.Duration, &p.Completed, &p.UpdatedAt,
	)
	p.MediaItem.Type = media.MediaType(typ)
	return p, err
}
