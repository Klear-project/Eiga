package scanner

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
)

var videoExtensions = map[string]bool{
	".mp4":  true,
	".mkv":  true,
	".webm": true,
	".mov":  true,
	".m4v":  true,
	".avi":  true,
	".ts":   true,
}

// HookDispatcher allows optional plugin hook notifications during scans.
type HookDispatcher interface {
	DispatchHook(hook string, params any) ([]byte, error)
}

// IsVideoFile reports whether name has a supported video extension.
func IsVideoFile(name string) bool {
	return videoExtensions[strings.ToLower(filepath.Ext(name))]
}

type Scanner struct {
	db        *database.DB
	libraries map[string]config.LibraryConfig
	hooks     HookDispatcher
	mu        sync.Mutex
}

func NewScanner(db *database.DB, libraries map[string]config.LibraryConfig) *Scanner {
	return &Scanner{
		db:        db,
		libraries: libraries,
	}
}

// SetHookDispatcher attaches an optional plugin hook dispatcher for media.scanned events.
func (s *Scanner) SetHookDispatcher(h HookDispatcher) {
	s.hooks = h
}

// ScanAll scans every enabled library. Errors in one library are logged and do
// not prevent other libraries from being scanned.
func (s *Scanner) ScanAll() error {
	var firstErr error
	for libID, lib := range s.libraries {
		if !lib.Enabled {
			continue
		}
		if err := s.ScanLibrary(libID); err != nil {
			log.Printf("scan library %q failed: %v", libID, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// ScanLibrary incrementally scans a single configured library into SQLite.
func (s *Scanner) ScanLibrary(libID string) error {
	lib, ok := s.libraries[libID]
	if !ok {
		return fmt.Errorf("unknown library %q", libID)
	}
	if !lib.Enabled {
		return nil
	}

	root := resolvePath(lib.Path)
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("access library %q path %q: %w", libID, root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("library %q path %q is not a directory", libID, root)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var items []media.MediaItem
	switch strings.ToLower(lib.Type) {
	case "movies":
		items = s.walkMovies(libID, root)
	case "shows":
		items = s.walkShows(libID, root)
	default:
		items = s.walkVideos(libID, root)
	}

	changed, err := s.syncItems(libID, items)
	if err != nil {
		return err
	}

	if s.hooks != nil {
		for _, item := range changed {
			if item.Type == media.TypeMovie || item.Type == media.TypeEpisode || item.Type == media.TypeVideo {
				if _, hookErr := s.hooks.DispatchHook("media.scanned", map[string]any{"media": item}); hookErr != nil {
					log.Printf("plugin hook media.scanned for %s: %v", item.ID, hookErr)
				}
			}
		}
	}

	return nil
}

func (s *Scanner) walkMovies(libID, root string) []media.MediaItem {
	var items []media.MediaItem
	var walkDir func(dir string)

	walkDir = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("skip unreadable directory %q: %v", dir, err)
			return
		}

		artRel := relativeArtwork(root, dir)
		folderName := ""
		if dir != root {
			folderName = filepath.Base(dir)
		}

		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			fullPath := filepath.Join(dir, name)
			if entry.IsDir() {
				walkDir(fullPath)
				continue
			}
			if !IsVideoFile(name) {
				continue
			}

			fi, err := entry.Info()
			if err != nil {
				log.Printf("stat %q: %v", fullPath, err)
				continue
			}

			rel := relPath(root, fullPath)
			title, year := ParseMovie(name, folderName)
			art := ""
			if dir != root {
				art = artRel
			}

			items = append(items, media.MediaItem{
				ID:           media.GenerateMediaID(libID, rel),
				LibraryID:    libID,
				Type:         media.TypeMovie,
				Title:        title,
				RelativePath: rel,
				FileSize:     fi.Size(),
				MTime:        fi.ModTime().Unix(),
				Year:         year,
				ArtworkPath:  art,
			})
		}
	}

	walkDir(root)
	return items
}

func (s *Scanner) walkShows(libID, root string) []media.MediaItem {
	var items []media.MediaItem

	seriesEntries, err := os.ReadDir(root)
	if err != nil {
		log.Printf("skip unreadable shows root %q: %v", root, err)
		return items
	}

	for _, se := range seriesEntries {
		seriesName := se.Name()
		if strings.HasPrefix(seriesName, ".") || !se.IsDir() {
			continue
		}

		seriesDir := filepath.Join(root, seriesName)
		seriesRel := media.NormalizeRelPath(seriesName)
		seriesID := media.GenerateMediaID(libID, seriesRel)
		seriesArt := relativeArtwork(root, seriesDir)

		sfi, err := se.Info()
		var seriesMTime int64
		if err == nil {
			seriesMTime = sfi.ModTime().Unix()
		}

		items = append(items, media.MediaItem{
			ID:           seriesID,
			LibraryID:    libID,
			Type:         media.TypeSeries,
			Title:        seriesName,
			RelativePath: seriesRel,
			MTime:        seriesMTime,
			ArtworkPath:  seriesArt,
		})

		subEntries, err := os.ReadDir(seriesDir)
		if err != nil {
			log.Printf("skip unreadable series directory %q: %v", seriesDir, err)
			continue
		}

		for _, sub := range subEntries {
			subName := sub.Name()
			if strings.HasPrefix(subName, ".") {
				continue
			}
			subPath := filepath.Join(seriesDir, subName)

			if sub.IsDir() {
				seasonRel := relPath(root, subPath)
				seasonID := media.GenerateMediaID(libID, seasonRel)
				seasonNum := ParseSeasonNumber(subName)
				seasonArt := relativeArtwork(root, subPath)
				if seasonArt == "" {
					seasonArt = seriesArt
				}

				var seasonMTime int64
				if fi, err := sub.Info(); err == nil {
					seasonMTime = fi.ModTime().Unix()
				}

				items = append(items, media.MediaItem{
					ID:           seasonID,
					LibraryID:    libID,
					ParentID:     seriesID,
					Type:         media.TypeSeason,
					Title:        subName,
					RelativePath: seasonRel,
					MTime:        seasonMTime,
					SeasonNumber: seasonNum,
					ArtworkPath:  seasonArt,
				})

				items = append(items, s.walkEpisodeDir(libID, root, subPath, seasonID, seasonNum, seasonArt)...)
				continue
			}

			if IsVideoFile(subName) {
				if ep, ok := buildEpisodeItem(libID, root, subPath, seriesID, 0, seriesArt, sub); ok {
					items = append(items, ep)
				}
			}
		}
	}

	return items
}

func (s *Scanner) walkEpisodeDir(libID, root, dir, parentID string, defaultSeason int, fallbackArt string) []media.MediaItem {
	var items []media.MediaItem
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("skip unreadable season directory %q: %v", dir, err)
		return items
	}

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(dir, name)
		if entry.IsDir() {
			items = append(items, s.walkEpisodeDir(libID, root, fullPath, parentID, defaultSeason, fallbackArt)...)
			continue
		}
		if !IsVideoFile(name) {
			continue
		}
		if ep, ok := buildEpisodeItem(libID, root, fullPath, parentID, defaultSeason, fallbackArt, entry); ok {
			items = append(items, ep)
		}
	}
	return items
}

func buildEpisodeItem(libID, root, fullPath, parentID string, defaultSeason int, fallbackArt string, entry os.DirEntry) (media.MediaItem, bool) {
	fi, err := entry.Info()
	if err != nil {
		log.Printf("stat %q: %v", fullPath, err)
		return media.MediaItem{}, false
	}

	rel := relPath(root, fullPath)
	season, epNum, epTitle := ParseEpisode(rel)
	if season == 0 && defaultSeason > 0 {
		season = defaultSeason
	}
	if epTitle == "" {
		if epNum > 0 {
			epTitle = fmt.Sprintf("Episode %d", epNum)
		} else {
			epTitle = cleanTitle(stripExtension(entry.Name()))
		}
	}

	return media.MediaItem{
		ID:            media.GenerateMediaID(libID, rel),
		LibraryID:     libID,
		ParentID:      parentID,
		Type:          media.TypeEpisode,
		Title:         epTitle,
		RelativePath:  rel,
		FileSize:      fi.Size(),
		MTime:         fi.ModTime().Unix(),
		SeasonNumber:  season,
		EpisodeNumber: epNum,
		ArtworkPath:   fallbackArt,
	}, true
}

func (s *Scanner) walkVideos(libID, root string) []media.MediaItem {
	var items []media.MediaItem
	var walkDir func(dir, parentID string)

	walkDir = func(dir, parentID string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("skip unreadable directory %q: %v", dir, err)
			return
		}

		dirArt := ""
		if dir != root {
			dirArt = relativeArtwork(root, dir)
		}

		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			fullPath := filepath.Join(dir, name)
			rel := relPath(root, fullPath)
			id := media.GenerateMediaID(libID, rel)

			if entry.IsDir() {
				var mtime int64
				if fi, err := entry.Info(); err == nil {
					mtime = fi.ModTime().Unix()
				}
				folderArt := relativeArtwork(root, fullPath)
				items = append(items, media.MediaItem{
					ID:           id,
					LibraryID:    libID,
					ParentID:     parentID,
					Type:         media.TypeFolder,
					Title:        name,
					RelativePath: rel,
					MTime:        mtime,
					ArtworkPath:  folderArt,
				})
				walkDir(fullPath, id)
				continue
			}

			if !IsVideoFile(name) {
				continue
			}
			fi, err := entry.Info()
			if err != nil {
				log.Printf("stat %q: %v", fullPath, err)
				continue
			}
			items = append(items, media.MediaItem{
				ID:           id,
				LibraryID:    libID,
				ParentID:     parentID,
				Type:         media.TypeVideo,
				Title:        cleanTitle(stripExtension(name)),
				RelativePath: rel,
				FileSize:     fi.Size(),
				MTime:        fi.ModTime().Unix(),
				ArtworkPath:  dirArt,
			})
		}
	}

	walkDir(root, "")
	return items
}

type existingItem struct {
	parentID      string
	itemType      string
	title         string
	relativePath  string
	fileSize      int64
	mtime         int64
	year          int
	seasonNumber  int
	episodeNumber int
	artworkPath   string
}

func (s *Scanner) syncItems(libID string, items []media.MediaItem) ([]media.MediaItem, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin scan tx: %w", err)
	}
	defer tx.Rollback()

	existing := make(map[string]existingItem)
	rows, err := tx.Query(
		`SELECT id, parent_id, type, title, relative_path, file_size, mtime, year, season_number, episode_number, artwork_path
		 FROM media_items WHERE library_id = ?`,
		libID,
	)
	if err != nil {
		return nil, fmt.Errorf("query existing items: %w", err)
	}
	for rows.Next() {
		var id string
		var ex existingItem
		if err := rows.Scan(
			&id, &ex.parentID, &ex.itemType, &ex.title, &ex.relativePath,
			&ex.fileSize, &ex.mtime, &ex.year, &ex.seasonNumber, &ex.episodeNumber, &ex.artworkPath,
		); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan existing item: %w", err)
		}
		existing[id] = ex
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate existing items: %w", err)
	}
	rows.Close()

	stmt, err := tx.Prepare(`
		INSERT INTO media_items (
			id, library_id, parent_id, type, title, relative_path, file_size, mtime,
			duration, year, season_number, episode_number, artwork_path, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			parent_id = excluded.parent_id,
			type = excluded.type,
			title = excluded.title,
			relative_path = excluded.relative_path,
			file_size = excluded.file_size,
			mtime = excluded.mtime,
			year = excluded.year,
			season_number = excluded.season_number,
			episode_number = excluded.episode_number,
			artwork_path = excluded.artwork_path,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return nil, fmt.Errorf("prepare upsert: %w", err)
	}
	defer stmt.Close()

	seen := make(map[string]bool, len(items))
	var changed []media.MediaItem
	now := time.Now().UTC()

	for _, item := range items {
		seen[item.ID] = true
		if ex, ok := existing[item.ID]; ok && !itemChanged(ex, item) {
			continue
		}
		if _, err := stmt.Exec(
			item.ID, item.LibraryID, item.ParentID, string(item.Type), item.Title,
			item.RelativePath, item.FileSize, item.MTime, item.Duration,
			item.Year, item.SeasonNumber, item.EpisodeNumber, item.ArtworkPath,
			now, now,
		); err != nil {
			return nil, fmt.Errorf("upsert item %s: %w", item.ID, err)
		}
		changed = append(changed, item)
	}

	for id := range existing {
		if !seen[id] {
			if _, err := tx.Exec(`DELETE FROM media_items WHERE id = ?`, id); err != nil && err != sql.ErrNoRows {
				return nil, fmt.Errorf("prune item %s: %w", id, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit scan tx: %w", err)
	}
	return changed, nil
}

func itemChanged(ex existingItem, item media.MediaItem) bool {
	return ex.parentID != item.ParentID ||
		ex.itemType != string(item.Type) ||
		ex.title != item.Title ||
		ex.relativePath != item.RelativePath ||
		ex.fileSize != item.FileSize ||
		ex.mtime != item.MTime ||
		ex.year != item.Year ||
		ex.seasonNumber != item.SeasonNumber ||
		ex.episodeNumber != item.EpisodeNumber ||
		ex.artworkPath != item.ArtworkPath
}

func relPath(root, target string) string {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return media.NormalizeRelPath(target)
	}
	return media.NormalizeRelPath(rel)
}

func relativeArtwork(root, dir string) string {
	art := DiscoverArtwork(dir)
	if art == "" {
		return ""
	}
	return relPath(root, art)
}

func resolvePath(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return abs
}
