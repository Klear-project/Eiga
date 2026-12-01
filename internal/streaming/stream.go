package streaming

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/scanner"
)

const sessionCookieName = "eiga_session"

var videoContentTypes = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".webm": "video/webm",
	".mov":  "video/quicktime",
	".mkv":  "video/x-matroska",
	".avi":  "video/x-msvideo",
	".ts":   "video/mp2t",
}

// Handler serves Range-capable media streams, subtitle tracks, and downloads.
type Handler struct {
	cfg     *config.Config
	db      *database.DB
	auth    *auth.Service
	remuxer *Remuxer
}

// NewHandler creates a streaming Handler.
func NewHandler(cfg *config.Config, db *database.DB, authService *auth.Service) *Handler {
	mediaCfg := cfg.Media
	if mediaCfg.CachePath != "" {
		mediaCfg.CachePath = cfg.ResolvePath(mediaCfg.CachePath)
	}
	return &Handler{
		cfg:     cfg,
		db:      db,
		auth:    authService,
		remuxer: NewRemuxer(&mediaCfg),
	}
}

// SetRemuxer overrides the Remuxer used for on-demand container remuxing.
func (h *Handler) SetRemuxer(r *Remuxer) {
	h.remuxer = r
}

// ServeMedia streams media directly from disk using HTTP Range requests.
func (h *Handler) ServeMedia(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("download") == "true" {
		h.ServeDownload(w, r)
		return
	}

	mediaID := r.PathValue("id")
	if isInvalidID(mediaID) {
		http.Error(w, "invalid media id", http.StatusForbidden)
		return
	}

	if !h.authorizeMediaRequest(r, mediaID) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	absPath, _, err := h.resolveMediaFile(mediaID)
	if err != nil {
		writeResolveError(w, err)
		return
	}

	servePath := absPath
	if r.URL.Query().Get("remux") == "true" && h.remuxer != nil {
		if needs, err := h.remuxer.NeedsRemux(absPath); err == nil && needs {
			if remuxed, remuxErr := h.remuxer.Remux(absPath, mediaID); remuxErr == nil && remuxed != "" {
				servePath = remuxed
			}
		}
	}

	f, err := os.Open(servePath)
	if err != nil {
		http.Error(w, "media file not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.Error(w, "media file not found", http.StatusNotFound)
		return
	}

	if ct, ok := videoContentTypes[strings.ToLower(filepath.Ext(servePath))]; ok {
		w.Header().Set("Content-Type", ct)
	}
	// Allow token-authenticated Chromecast receivers to stream across origins without exposing cookies.
	if r.URL.Query().Get("token") != "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}

	http.ServeContent(w, r, filepath.Base(servePath), fi.ModTime(), f)
}

// ServeDownload streams the original media file as an attachment preserving its filename.
func (h *Handler) ServeDownload(w http.ResponseWriter, r *http.Request) {
	mediaID := r.PathValue("id")
	if isInvalidID(mediaID) {
		http.Error(w, "invalid media id", http.StatusForbidden)
		return
	}

	if !h.authorizeMediaRequest(r, mediaID) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if !h.cfg.Media.DownloadEnabled {
		http.Error(w, "downloads are disabled", http.StatusForbidden)
		return
	}

	absPath, _, err := h.resolveMediaFile(mediaID)
	if err != nil {
		writeResolveError(w, err)
		return
	}

	f, err := os.Open(absPath)
	if err != nil {
		http.Error(w, "media file not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		http.Error(w, "media file not found", http.StatusNotFound)
		return
	}

	filename := filepath.Base(absPath)
	safeName := strings.NewReplacer("\r", "", "\n", "", `"`, `'`).Replace(filename)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	if ct, ok := videoContentTypes[strings.ToLower(filepath.Ext(absPath))]; ok {
		w.Header().Set("Content-Type", ct)
	}

	http.ServeContent(w, r, filename, fi.ModTime(), f)
}

// ServeSubtitle serves sidecar .vtt files directly or converts .srt to WebVTT on-the-fly.
func (h *Handler) ServeSubtitle(w http.ResponseWriter, r *http.Request) {
	mediaID := r.PathValue("id")
	subID := r.PathValue("sub_id")
	if isInvalidID(mediaID) || isInvalidID(subID) {
		http.Error(w, "invalid subtitle request", http.StatusForbidden)
		return
	}

	if !h.authorizeMediaRequest(r, mediaID) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	absMediaPath, libRoot, err := h.resolveMediaFile(mediaID)
	if err != nil {
		writeResolveError(w, err)
		return
	}

	subs := scanner.DiscoverSubtitles(absMediaPath)
	var match *media.SubtitleInfo
	for i := range subs {
		if subs[i].ID == subID {
			match = &subs[i]
			break
		}
	}
	if match == nil {
		http.Error(w, "subtitle not found", http.StatusNotFound)
		return
	}

	subAbsPath := filepath.Clean(filepath.Join(filepath.Dir(absMediaPath), match.RelPath))
	if !isWithinRoot(libRoot, subAbsPath) {
		http.Error(w, "forbidden subtitle path", http.StatusForbidden)
		return
	}

	f, err := os.Open(subAbsPath)
	if err != nil {
		http.Error(w, "subtitle file not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	if r.URL.Query().Get("token") != "" {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}

	if strings.EqualFold(match.Format, "vtt") {
		fi, statErr := f.Stat()
		if statErr == nil {
			http.ServeContent(w, r, match.RelPath, fi.ModTime(), f)
			return
		}
	}

	if err := ConvertSRTtoWebVTT(f, w); err != nil {
		http.Error(w, "failed to convert subtitle", http.StatusInternalServerError)
		return
	}
}

func (h *Handler) authorizeMediaRequest(r *http.Request, mediaID string) bool {
	if token := r.URL.Query().Get("token"); token != "" {
		if _, err := h.auth.ValidateStreamToken(token, mediaID); err == nil {
			return true
		}
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		if _, err := h.auth.ValidateSession(cookie.Value); err == nil {
			return true
		}
	}
	return false
}

var (
	errMediaNotFound  = errors.New("media not found")
	errMediaForbidden = errors.New("forbidden media path")
	errNotStreamable  = errors.New("media item is not a file")
)

func (h *Handler) resolveMediaFile(mediaID string) (absPath string, libRoot string, err error) {
	var libID, relPath, itemType string
	rowErr := h.db.QueryRow(
		`SELECT library_id, relative_path, type FROM media_items WHERE id = ?`,
		mediaID,
	).Scan(&libID, &relPath, &itemType)
	if errors.Is(rowErr, sql.ErrNoRows) {
		return "", "", errMediaNotFound
	}
	if rowErr != nil {
		return "", "", rowErr
	}

	switch media.MediaType(itemType) {
	case media.TypeMovie, media.TypeEpisode, media.TypeVideo:
	default:
		return "", "", errNotStreamable
	}

	lib, ok := h.cfg.Libraries[libID]
	if !ok || !lib.Enabled {
		return "", "", errMediaNotFound
	}

	libRoot = h.cfg.ResolvePath(lib.Path)
	resolved, err := safeJoinRoot(libRoot, relPath)
	if err != nil {
		return "", "", errMediaForbidden
	}
	return resolved, libRoot, nil
}

func writeResolveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errMediaNotFound):
		http.Error(w, "media not found", http.StatusNotFound)
	case errors.Is(err, errMediaForbidden):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, errNotStreamable):
		http.Error(w, "media item is not streamable", http.StatusBadRequest)
	default:
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

func isInvalidID(id string) bool {
	return id == "" || strings.Contains(id, "..") || strings.ContainsAny(id, "/\\\x00")
}

func safeJoinRoot(root, relPath string) (string, error) {
	if root == "" || relPath == "" || strings.ContainsRune(relPath, 0) {
		return "", errMediaForbidden
	}
	norm := filepath.FromSlash(strings.ReplaceAll(relPath, "\\", "/"))
	if filepath.IsAbs(norm) {
		return "", errMediaForbidden
	}
	cleanRoot := filepath.Clean(root)
	target := filepath.Clean(filepath.Join(cleanRoot, norm))
	if !isWithinRoot(cleanRoot, target) {
		return "", errMediaForbidden
	}
	return target, nil
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
