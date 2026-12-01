package server

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/scanner"
)

type librarySummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Enabled   bool   `json:"enabled"`
	ItemCount int    `json:"item_count"`
}

type mediaItemResponse struct {
	media.MediaItem
	ArtworkURL string `json:"artwork_url,omitempty"`
}

type progressSummary struct {
	Position  float64 `json:"position"`
	Duration  float64 `json:"duration"`
	Completed bool    `json:"completed"`
}

type breadcrumb struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type mediaDetailResponse struct {
	media.MediaItem
	ArtworkURL  string           `json:"artwork_url,omitempty"`
	Progress    *progressSummary `json:"progress,omitempty"`
	Breadcrumbs []breadcrumb     `json:"breadcrumbs,omitempty"`
}

type episodeItem struct {
	media.MediaItem
	ArtworkURL string           `json:"artwork_url,omitempty"`
	Progress   *progressSummary `json:"progress,omitempty"`
}

type seasonGroup struct {
	ID           string        `json:"id,omitempty"`
	SeasonNumber int           `json:"season_number"`
	Title        string        `json:"title"`
	ArtworkURL   string        `json:"artwork_url,omitempty"`
	Episodes     []episodeItem `json:"episodes"`
}

type subtitleResponse struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Format   string `json:"format"`
	URL      string `json:"url"`
}

func (s *Server) registerMediaRoutes() {
	s.Router.HandleFunc("GET /api/config", s.RequireAuth(s.handlePublicConfig))
	s.Router.HandleFunc("GET /api/libraries", s.RequireAuth(s.handleListLibraries))
	s.Router.HandleFunc("GET /api/libraries/{id}", s.RequireAuth(s.handleGetLibrary))
	s.Router.HandleFunc("POST /api/libraries/{id}/scan", s.RequireAuth(s.handleScanLibrary))

	s.Router.HandleFunc("GET /api/media", s.RequireAuth(s.handleListMedia))
	s.Router.HandleFunc("GET /api/media/{id}", s.RequireAuth(s.handleGetMedia))
	s.Router.HandleFunc("GET /api/media/{id}/metadata", s.RequireAuth(s.handleGetMedia))
	s.Router.HandleFunc("GET /api/media/{id}/artwork", s.RequireAuth(s.handleServeArtwork))
	s.Router.HandleFunc("GET /api/media/{id}/episodes", s.RequireAuth(s.handleGetEpisodes))
	s.Router.HandleFunc("GET /api/media/{id}/subtitles", s.RequireAuth(s.handleGetSubtitles))
	s.Router.HandleFunc("GET /api/media/{id}/stream-token", s.RequireAuth(s.handleGetStreamToken))

	s.Router.HandleFunc("GET /api/search", s.RequireAuth(s.handleSearch))
}

func (s *Server) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"public_url":       s.Config.Server.PublicURL,
		"casting_enabled":  s.Config.Casting.Enabled,
		"download_enabled": s.Config.Media.DownloadEnabled,
	})
}

func (s *Server) handleListLibraries(w http.ResponseWriter, r *http.Request) {
	ids := make([]string, 0, len(s.Config.Libraries))
	for id, lib := range s.Config.Libraries {
		if lib.Enabled {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	result := make([]librarySummary, 0, len(ids))
	for _, id := range ids {
		lib := s.Config.Libraries[id]
		count, err := s.countLibraryItems(id, lib.Type)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to count library items")
			return
		}
		result = append(result, librarySummary{
			ID:        id,
			Name:      lib.Name,
			Type:      lib.Type,
			Enabled:   lib.Enabled,
			ItemCount: count,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"libraries": result})
}

func (s *Server) handleGetLibrary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	lib, ok := s.Config.Libraries[id]
	if !ok || !lib.Enabled {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}

	count, err := s.countLibraryItems(id, lib.Type)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count library items")
		return
	}

	writeJSON(w, http.StatusOK, librarySummary{
		ID:        id,
		Name:      lib.Name,
		Type:      lib.Type,
		Enabled:   lib.Enabled,
		ItemCount: count,
	})
}

func (s *Server) handleScanLibrary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	lib, ok := s.Config.Libraries[id]
	if !ok || !lib.Enabled {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}

	if err := s.Scanner.ScanLibrary(id); err != nil {
		writeError(w, http.StatusInternalServerError, "library scan failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "library_id": id})
}

func (s *Server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	libID := strings.TrimSpace(q.Get("library_id"))
	itemType := strings.TrimSpace(q.Get("type"))
	sortBy := strings.TrimSpace(q.Get("sort"))
	hasParent := q.Has("parent_id")
	parentID := strings.TrimSpace(q.Get("parent_id"))

	limit := 100
	if rawLimit := q.Get("limit"); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			if n > 500 {
				n = 500
			}
			limit = n
		}
	}
	offset := 0
	if rawOffset := q.Get("offset"); rawOffset != "" {
		if n, err := strconv.Atoi(rawOffset); err == nil && n >= 0 {
			offset = n
		}
	}

	enabledLibs := s.enabledLibraryIDs()
	if len(enabledLibs) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"items": []mediaItemResponse{}})
		return
	}

	var where []string
	var args []any

	if libID != "" {
		lib, ok := s.Config.Libraries[libID]
		if !ok || !lib.Enabled {
			writeError(w, http.StatusNotFound, "library not found")
			return
		}
		where = append(where, "library_id = ?")
		args = append(args, libID)
	} else {
		placeholders := strings.Repeat("?,", len(enabledLibs))
		placeholders = strings.TrimSuffix(placeholders, ",")
		where = append(where, "library_id IN ("+placeholders+")")
		for _, id := range enabledLibs {
			args = append(args, id)
		}
	}

	if itemType != "" {
		where = append(where, "type = ?")
		args = append(args, itemType)
	}

	if hasParent {
		where = append(where, "parent_id = ?")
		args = append(args, parentID)
	} else if itemType == "" {
		where = append(where, "parent_id = ''")
	}

	orderClause := "CASE WHEN type = 'folder' THEN 0 ELSE 1 END, title COLLATE NOCASE ASC"
	switch sortBy {
	case "recent":
		orderClause = "created_at DESC, title COLLATE NOCASE ASC"
	case "year":
		orderClause = "year DESC, title COLLATE NOCASE ASC"
	}

	query := `SELECT id, library_id, parent_id, type, title, relative_path, file_size, mtime,
	                 duration, year, season_number, episode_number, artwork_path, created_at, updated_at
	          FROM media_items`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY " + orderClause + " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := s.DB.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list media")
		return
	}
	defer rows.Close()

	items := make([]mediaItemResponse, 0)
	for rows.Next() {
		item, err := scanMediaItem(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read media item")
			return
		}
		items = append(items, toMediaItemResponse(item))
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate media items")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	item, err := s.lookupMediaItem(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load media item")
		return
	}

	resp := mediaDetailResponse{
		MediaItem:  *item,
		ArtworkURL: artworkURL(item),
	}

	if user, ok := UserFromContext(r.Context()); ok {
		var pos, dur float64
		var completed bool
		err := s.DB.QueryRow(
			`SELECT position, duration, completed FROM watch_progress WHERE user_id = ? AND media_id = ?`,
			user.ID, item.ID,
		).Scan(&pos, &dur, &completed)
		if err == nil {
			resp.Progress = &progressSummary{
				Position:  pos,
				Duration:  dur,
				Completed: completed,
			}
		}
	}

	resp.Breadcrumbs = s.loadBreadcrumbs(item.ParentID)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleServeArtwork(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	item, err := s.lookupMediaItem(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load media item")
		return
	}
	if item.ArtworkPath == "" {
		writeError(w, http.StatusNotFound, "artwork not found")
		return
	}

	lib, ok := s.Config.Libraries[item.LibraryID]
	if !ok || !lib.Enabled {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}

	absPath, err := ResolveSafeLibraryPath(s.Config.ResolvePath(lib.Path), item.ArtworkPath)
	if err != nil {
		writeError(w, http.StatusForbidden, "invalid artwork path")
		return
	}

	f, err := os.Open(absPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "artwork file not found")
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		writeError(w, http.StatusNotFound, "artwork file not found")
		return
	}

	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(absPath), fi.ModTime(), f)
}

func (s *Server) handleGetEpisodes(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	series, err := s.lookupMediaItem(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "series not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load series")
		return
	}

	user, _ := UserFromContext(r.Context())
	userID := ""
	if user != nil {
		userID = user.ID
	}

	// Load seasons for this series.
	seasonMap := make(map[int]*seasonGroup)
	sRows, err := s.DB.Query(
		`SELECT id, title, season_number, artwork_path
		 FROM media_items
		 WHERE parent_id = ? AND type = 'season'
		 ORDER BY season_number ASC, title COLLATE NOCASE ASC`,
		series.ID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load seasons")
		return
	}
	for sRows.Next() {
		var sID, sTitle, sArt string
		var sNum int
		if err := sRows.Scan(&sID, &sTitle, &sNum, &sArt); err != nil {
			sRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to scan season")
			return
		}
		artURL := ""
		if sArt != "" {
			artURL = "/api/media/" + sID + "/artwork"
		}
		seasonMap[sNum] = &seasonGroup{
			ID:           sID,
			SeasonNumber: sNum,
			Title:        sTitle,
			ArtworkURL:   artURL,
			Episodes:     make([]episodeItem, 0),
		}
	}
	sRows.Close()

	// Load all episodes belonging to this series (either via season folder or directly under series).
	epRows, err := s.DB.Query(`
		SELECT m.id, m.library_id, m.parent_id, m.type, m.title, m.relative_path, m.file_size, m.mtime,
		       m.duration, m.year, m.season_number, m.episode_number, m.artwork_path, m.created_at, m.updated_at,
		       wp.position, wp.duration, wp.completed
		FROM media_items m
		LEFT JOIN watch_progress wp ON wp.media_id = m.id AND wp.user_id = ?
		WHERE m.type = 'episode'
		  AND (m.parent_id = ? OR m.parent_id IN (SELECT id FROM media_items WHERE parent_id = ? AND type = 'season'))
		ORDER BY m.season_number ASC, m.episode_number ASC, m.title COLLATE NOCASE ASC
	`, userID, series.ID, series.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load episodes")
		return
	}
	defer epRows.Close()

	allEpisodes := make([]episodeItem, 0)
	for epRows.Next() {
		var item media.MediaItem
		var wpPos, wpDur sql.NullFloat64
		var wpComp sql.NullBool
		if err := epRows.Scan(
			&item.ID, &item.LibraryID, &item.ParentID, &item.Type, &item.Title,
			&item.RelativePath, &item.FileSize, &item.MTime, &item.Duration,
			&item.Year, &item.SeasonNumber, &item.EpisodeNumber, &item.ArtworkPath,
			&item.CreatedAt, &item.UpdatedAt,
			&wpPos, &wpDur, &wpComp,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan episode")
			return
		}

		ep := episodeItem{
			MediaItem:  item,
			ArtworkURL: artworkURL(&item),
		}
		if wpPos.Valid {
			ep.Progress = &progressSummary{
				Position:  wpPos.Float64,
				Duration:  wpDur.Float64,
				Completed: wpComp.Bool,
			}
		}
		allEpisodes = append(allEpisodes, ep)

		grp, ok := seasonMap[item.SeasonNumber]
		if !ok {
			title := fmt.Sprintf("Season %d", item.SeasonNumber)
			if item.SeasonNumber == 0 {
				title = "Episodes"
			}
			grp = &seasonGroup{
				SeasonNumber: item.SeasonNumber,
				Title:        title,
				Episodes:     make([]episodeItem, 0),
			}
			seasonMap[item.SeasonNumber] = grp
		}
		grp.Episodes = append(grp.Episodes, ep)
	}
	if err := epRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate episodes")
		return
	}

	seasonNums := make([]int, 0, len(seasonMap))
	for num := range seasonMap {
		seasonNums = append(seasonNums, num)
	}
	sort.Ints(seasonNums)

	seasons := make([]seasonGroup, 0, len(seasonNums))
	for _, num := range seasonNums {
		seasons = append(seasons, *seasonMap[num])
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"series":   toMediaItemResponse(*series),
		"seasons":  seasons,
		"episodes": allEpisodes,
	})
}

func (s *Server) handleGetSubtitles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	item, err := s.lookupMediaItem(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load media item")
		return
	}

	lib, ok := s.Config.Libraries[item.LibraryID]
	if !ok || !lib.Enabled {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}

	absPath, err := ResolveSafeLibraryPath(s.Config.ResolvePath(lib.Path), item.RelativePath)
	if err != nil {
		writeError(w, http.StatusForbidden, "invalid media path")
		return
	}

	discovered := scanner.DiscoverSubtitles(absPath)
	out := make([]subtitleResponse, 0, len(discovered))
	for _, sub := range discovered {
		out = append(out, subtitleResponse{
			ID:       sub.ID,
			Language: sub.Language,
			Label:    sub.Label,
			Format:   sub.Format,
			URL:      fmt.Sprintf("/media/%s/subtitles/%s", id, sub.ID),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"subtitles": out})
}

func (s *Server) handleGetStreamToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.lookupMediaItem(id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media item not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load media item")
		return
	}

	user, _ := UserFromContext(r.Context())
	const tokenTTL = 4 * time.Hour
	token, err := s.Auth.GenerateStreamToken(user.ID, id, tokenTTL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate stream token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_in": int(tokenTTL.Seconds()),
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"query": "", "items": []mediaItemResponse{}})
		return
	}

	enabledLibs := s.enabledLibraryIDs()
	if len(enabledLibs) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"query": q, "items": []mediaItemResponse{}})
		return
	}

	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	pattern := "%" + escaped + "%"

	placeholders := strings.Repeat("?,", len(enabledLibs))
	placeholders = strings.TrimSuffix(placeholders, ",")

	args := make([]any, 0, len(enabledLibs)+1)
	for _, id := range enabledLibs {
		args = append(args, id)
	}
	args = append(args, pattern)

	rows, err := s.DB.Query(`
		SELECT id, library_id, parent_id, type, title, relative_path, file_size, mtime,
		       duration, year, season_number, episode_number, artwork_path, created_at, updated_at
		FROM media_items
		WHERE library_id IN (`+placeholders+`)
		  AND type IN ('movie', 'series', 'episode', 'video')
		  AND title LIKE ? ESCAPE '\' COLLATE NOCASE
		ORDER BY title COLLATE NOCASE ASC
		LIMIT 50
	`, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "search failed")
		return
	}
	defer rows.Close()

	items := make([]mediaItemResponse, 0)
	for rows.Next() {
		item, err := scanMediaItem(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read search result")
			return
		}
		items = append(items, toMediaItemResponse(item))
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "search iteration failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"query": q,
		"items": items,
	})
}

func (s *Server) countLibraryItems(libID, libType string) (int, error) {
	itemType := "video"
	switch strings.ToLower(libType) {
	case "movies":
		itemType = "movie"
	case "shows":
		itemType = "series"
	}
	var count int
	err := s.DB.QueryRow(
		`SELECT COUNT(*) FROM media_items WHERE library_id = ? AND type = ?`,
		libID, itemType,
	).Scan(&count)
	return count, err
}

func (s *Server) enabledLibraryIDs() []string {
	ids := make([]string, 0, len(s.Config.Libraries))
	for id, lib := range s.Config.Libraries {
		if lib.Enabled {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (s *Server) lookupMediaItem(id string) (*media.MediaItem, error) {
	if id == "" || strings.ContainsAny(id, "/\\.") {
		return nil, sql.ErrNoRows
	}
	row := s.DB.QueryRow(`
		SELECT id, library_id, parent_id, type, title, relative_path, file_size, mtime,
		       duration, year, season_number, episode_number, artwork_path, created_at, updated_at
		FROM media_items WHERE id = ?
	`, id)
	item, err := scanMediaItem(row)
	if err != nil {
		return nil, err
	}
	lib, ok := s.Config.Libraries[item.LibraryID]
	if !ok || !lib.Enabled {
		return nil, sql.ErrNoRows
	}
	return &item, nil
}

func (s *Server) loadBreadcrumbs(parentID string) []breadcrumb {
	var chain []breadcrumb
	cur := parentID
	for depth := 0; cur != "" && depth < 16; depth++ {
		var title, nextParent string
		err := s.DB.QueryRow(`SELECT title, parent_id FROM media_items WHERE id = ?`, cur).Scan(&title, &nextParent)
		if err != nil {
			break
		}
		chain = append(chain, breadcrumb{ID: cur, Title: title})
		cur = nextParent
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMediaItem(r rowScanner) (media.MediaItem, error) {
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

func toMediaItemResponse(item media.MediaItem) mediaItemResponse {
	return mediaItemResponse{
		MediaItem:  item,
		ArtworkURL: artworkURL(&item),
	}
}

func artworkURL(item *media.MediaItem) string {
	if item.ArtworkPath == "" {
		return ""
	}
	return "/api/media/" + item.ID + "/artwork"
}

// ResolveSafeLibraryPath joins relPath under libRoot and verifies containment
// within libRoot, preventing path traversal attacks.
func ResolveSafeLibraryPath(libRoot, relPath string) (string, error) {
	if libRoot == "" || relPath == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.ContainsRune(relPath, 0) {
		return "", fmt.Errorf("null byte in path")
	}
	cleanRoot := filepath.Clean(libRoot)
	normRel := filepath.FromSlash(strings.ReplaceAll(relPath, "\\", "/"))
	if filepath.IsAbs(normRel) {
		return "", fmt.Errorf("relative path cannot be absolute")
	}

	target := filepath.Clean(filepath.Join(cleanRoot, normRel))
	relCheck, err := filepath.Rel(cleanRoot, target)
	if err != nil {
		return "", fmt.Errorf("rel check failed: %w", err)
	}
	if relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes library root")
	}
	return target, nil
}

// Unused import guard for config if needed by other files
var _ = config.LibraryConfig{}
