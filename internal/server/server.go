package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/plugin"
	"github.com/Klear-project/Eiga/internal/streaming"
	"github.com/Klear-project/Eiga/internal/subtitles"
)

const (
	maxJSONBodyBytes   = 1 << 20 // 1 MiB
	streamTokenExpiry  = 6 * time.Hour
	sessionCookieConst = "eiga_session"
)

// Server handles HTTP API, streaming, plugin, and embedded frontend requests.
type Server struct {
	Config    *config.Config
	Store     *auth.Store
	Library   *library.Manager
	Plugins   *plugin.Manager
	Remuxer   *streaming.Remuxer
	Subtitles *subtitles.Manager
	Router    *http.ServeMux

	handler http.Handler
}

// NewServer constructs a Server wired with auth, library, streaming, plugins, middleware, and embedded UI routes.
func NewServer(cfg *config.Config, store *auth.Store, libMgr *library.Manager) *Server {
	pluginsDir := ""
	if cfg.Plugins.Directory != "" {
		pluginsDir = cfg.ResolvePath(cfg.Plugins.Directory)
	}
	pluginsMgr := plugin.NewManager(pluginsDir, cfg.Plugins.Enabled)
	_ = pluginsMgr.LoadPlugins()

	mediaCfg := cfg.Media
	if mediaCfg.CachePath != "" {
		mediaCfg.CachePath = cfg.ResolvePath(mediaCfg.CachePath)
	}

	s := &Server{
		Config:    cfg,
		Store:     store,
		Library:   libMgr,
		Plugins:   pluginsMgr,
		Remuxer:   streaming.NewRemuxer(&mediaCfg),
		Subtitles: subtitles.NewManager(cfg.Subtitles),
		Router:    http.NewServeMux(),
	}

	s.routes()
	s.handler = s.chainMiddleware(s.Router)
	return s
}

// ServeHTTP dispatches the request through the middleware chain and router.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.Router.HandleFunc("GET /api/auth/status", s.authStatus)
	s.Router.HandleFunc("GET /api/auth/me", s.RequireAuth(s.authMe))
	s.Router.HandleFunc("POST /api/auth/login", s.login)
	s.Router.HandleFunc("POST /api/auth/logout", s.logout)
	s.Router.HandleFunc("POST /api/auth/register", s.register)

	s.Router.HandleFunc("GET /api/config", s.RequireAuth(s.publicConfig))
	s.Router.HandleFunc("GET /api/library", s.RequireAuth(s.libraryHandler))
	s.Router.HandleFunc("POST /api/libraries/scan", s.RequireAuth(s.scanHandler))
	s.Router.HandleFunc("GET /api/items/", s.RequireAuth(s.itemHandler))

	s.Router.HandleFunc("GET /api/progress", s.RequireAuth(s.getProgress))
	s.Router.HandleFunc("PUT /api/progress", s.RequireAuth(s.saveProgress))
	s.Router.HandleFunc("POST /api/progress", s.RequireAuth(s.saveProgress))
	s.Router.HandleFunc("GET /api/history", s.RequireAuth(s.history))

	s.Router.HandleFunc("GET /api/media/stream-token", s.RequireAuth(s.streamToken))
	s.Router.HandleFunc("GET /api/subtitles/search", s.RequireAuth(s.searchSubtitles))
	s.Router.HandleFunc("POST /api/subtitles/download", s.RequireAuth(s.downloadSubtitle))
	s.Router.HandleFunc("GET /media/", s.media)
	s.Router.HandleFunc("HEAD /media/", s.media)

	s.registerPluginRoutes()
	s.registerStaticRoutes()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	defer r.Body.Close()
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.UserCount()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"setup_required":     n == 0,
		"allow_registration": s.Config.Auth.AllowRegistration,
	})
}

func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, u)
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if err := decodeJSON(w, r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	u, err := s.Store.Authenticate(c.Username, c.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	token, err := s.Store.CreateSession(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	auth.SetSessionCookie(w, token, isRequestSecure(r))
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if err := decodeJSON(w, r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	requesterIsAdmin := false
	if cur, ok := s.Store.UserFromRequest(r); ok && cur.IsAdmin {
		requesterIsAdmin = true
	}

	u, err := s.Store.CreateUserChecked(c.Username, c.Password, s.Config.Auth.AllowRegistration, requesterIsAdmin)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrRegistrationDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, auth.ErrUserExists):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	token, err := s.Store.CreateSession(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	auth.SetSessionCookie(w, token, isRequestSecure(r))
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieConst); err == nil {
		_ = s.Store.DeleteSession(c.Value)
	}
	auth.ClearSessionCookie(w, isRequestSecure(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) publicConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"public_url":                 s.Config.Server.PublicURL,
		"casting_enabled":            s.Config.Casting.Enabled,
		"download_enabled":           s.Config.Media.DownloadEnabled,
		"allow_registration":         s.Config.Auth.AllowRegistration,
		"subtitle_providers":         s.Subtitles.EnabledProviders(),
		"default_subtitle_languages": s.Config.Subtitles.DefaultLanguages,
	})
}

func (s *Server) getProgress(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFromContext(r.Context())
	p, err := s.Store.Progress(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) saveProgress(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFromContext(r.Context())
	var p auth.Progress
	if err := decodeJSON(w, r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := s.Store.SaveProgress(u.ID, p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.Plugins != nil {
		go func(userID int64, prog auth.Progress) {
			_, _ = s.Plugins.DispatchHook("on_media_progress", map[string]any{
				"user_id":          userID,
				"media_path":       prog.MediaPath,
				"position_seconds": prog.PositionSeconds,
				"duration_seconds": prog.DurationSeconds,
				"completed":        prog.Completed,
			})
		}(u.ID, p)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFromContext(r.Context())
	items, err := s.Store.History(u.ID, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) libraryHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Library.Get())
}

func (s *Server) scanHandler(w http.ResponseWriter, r *http.Request) {
	lib, err := s.Library.Rescan()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "scan failed")
		return
	}
	if s.Plugins != nil {
		go func(l library.Library) {
			_, _ = s.Plugins.DispatchHook("on_scan_complete", map[string]any{
				"movies": len(l.Movies),
				"tv":     len(l.TV),
				"anime":  len(l.Anime),
				"videos": len(l.Videos),
			})
		}(lib)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"movies": len(lib.Movies),
		"tv":     len(lib.TV),
		"anime":  len(lib.Anime),
		"videos": len(lib.Videos),
	})
}

func (s *Server) itemHandler(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/items/")
	if item, ok := s.Library.FindItem(id); ok {
		writeJSON(w, http.StatusOK, item)
		return
	}
	writeError(w, http.StatusNotFound, "item not found")
}

func (s *Server) streamToken(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFromContext(r.Context())
	mediaPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if mediaPath == "" {
		writeError(w, http.StatusBadRequest, "missing path")
		return
	}
	if _, err := s.resolveMediaPath(mediaPath); err != nil {
		writeError(w, http.StatusNotFound, "media not found")
		return
	}
	tok, err := s.Store.GenerateStreamToken(u.ID, mediaPath, streamTokenExpiry)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate stream token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      tok,
		"expires_in": int(streamTokenExpiry.Seconds()),
	})
}

func (s *Server) authorizeMediaRequest(r *http.Request, relPath string) bool {
	if _, ok := s.Store.UserFromRequest(r); ok {
		return true
	}
	if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" {
		uid, err := s.Store.ValidateStreamToken(tok, relPath)
		if err == nil {
			if _, ok := s.Store.UserByID(uid); ok {
				return true
			}
		}
	}
	return false
}

func (s *Server) resolveMediaPath(rel string) (string, error) {
	rel = strings.ReplaceAll(strings.TrimPrefix(rel, "/"), "\\", "/")
	cat, subRel, ok := strings.Cut(rel, "/")
	if !ok || subRel == "" {
		return "", errors.New("bad path")
	}
	var rootDir string
	if cat == "subcache" {
		rootDir = s.Library.SubtitleCacheDir()
		if rootDir == "" && s.Config.Subtitles.CachePath != "" {
			rootDir = s.Config.ResolvePath(s.Config.Subtitles.CachePath)
		}
	} else {
		rootDir = s.Library.Root(cat)
	}
	if rootDir == "" {
		return "", os.ErrNotExist
	}

	full := filepath.Join(rootDir, filepath.FromSlash(subRel))
	cleanRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", errors.New("bad path")
	}
	cleanFull, err := filepath.Abs(full)
	if err != nil || (cleanFull != cleanRoot && !strings.HasPrefix(cleanFull, cleanRoot+string(os.PathSeparator))) {
		return "", errors.New("bad path")
	}

	realRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		return "", err
	}
	realFull, err := filepath.EvalSymlinks(cleanFull)
	if err != nil {
		return "", err
	}
	if realFull != realRoot && !strings.HasPrefix(realFull, realRoot+string(os.PathSeparator)) {
		return "", errors.New("bad path")
	}
	return realFull, nil
}

func (s *Server) media(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/media/")
	rel = strings.ReplaceAll(rel, "\\", "/")
	if !s.authorizeMediaRequest(r, rel) {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	cleanFull, err := s.resolveMediaPath(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		writeError(w, http.StatusBadRequest, "bad path")
		return
	}

	info, err := os.Stat(cleanFull)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if info.IsDir() {
		writeError(w, http.StatusBadRequest, "not a media file")
		return
	}

	ext := strings.ToLower(filepath.Ext(cleanFull))
	if ext == ".srt" || ext == ".vtt" {
		s.serveSubtitle(w, r, cleanFull, ext)
		return
	}

	downloadParam := strings.ToLower(r.URL.Query().Get("download"))
	if downloadParam == "1" || downloadParam == "true" {
		if !s.Config.Media.DownloadEnabled {
			writeError(w, http.StatusForbidden, "downloads are disabled")
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(cleanFull)))
	}

	forceRemux := r.URL.Query().Get("remux") == "true"
	servePath, err := s.Remuxer.EnsureBrowserMP4(cleanFull, forceRemux)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("media preparation failed: %v", err))
		return
	}
	http.ServeFile(w, r, servePath)
}

func (s *Server) serveSubtitle(w http.ResponseWriter, r *http.Request, filePath, ext string) {
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	if ext == ".vtt" {
		http.ServeFile(w, r, filePath)
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	if err := streaming.ConvertSRTtoWebVTT(f, w); err != nil {
		writeError(w, http.StatusInternalServerError, "subtitle conversion failed")
	}
}
