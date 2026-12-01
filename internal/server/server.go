package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/plugin"
	"github.com/Klear-project/Eiga/internal/progress"
	"github.com/Klear-project/Eiga/internal/scanner"
	"github.com/Klear-project/Eiga/internal/streaming"
)

const maxJSONBodyBytes = 1 << 20 // 1 MiB

// Server handles HTTP API, streaming, and frontend requests.
type Server struct {
	Config    *config.Config
	DB        *database.DB
	Auth      *auth.Service
	Scanner   *scanner.Scanner
	Plugins   *plugin.Manager
	Streaming *streaming.Handler
	Progress  *progress.Service
	Router    *http.ServeMux

	handler http.Handler
}

// NewServer creates a Server with auth, media, plugin, progress, and streaming routes configured.
func NewServer(cfg *config.Config, db *database.DB, authService *auth.Service) *Server {
	pluginsMgr := plugin.NewManager(cfg.ResolvePath(cfg.Plugins.Directory), cfg.Plugins.Enabled)
	_ = pluginsMgr.LoadPlugins()

	sc := scanner.NewScanner(db, cfg.Libraries)
	sc.SetHookDispatcher(pluginsMgr)

	streamHandler := streaming.NewHandler(cfg, db, authService)
	progressSvc := progress.NewService(db, pluginsMgr)

	s := &Server{
		Config:    cfg,
		DB:        db,
		Auth:      authService,
		Scanner:   sc,
		Plugins:   pluginsMgr,
		Streaming: streamHandler,
		Progress:  progressSvc,
		Router:    http.NewServeMux(),
	}

	s.registerAuthRoutes()
	s.registerMediaRoutes()
	s.registerPluginRoutes()
	s.registerProgressRoutes()
	s.Router.HandleFunc("GET /media/{id}", s.Streaming.ServeMedia)
	s.Router.HandleFunc("GET /media/{id}/subtitles/{sub_id}", s.Streaming.ServeSubtitle)
	s.registerStaticRoutes()
	s.handler = s.chainMiddleware(s.Router)
	return s
}

// ServeHTTP dispatches the HTTP request through the server's middleware chain and router.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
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
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return err
		}
		return err
	}
	return nil
}
