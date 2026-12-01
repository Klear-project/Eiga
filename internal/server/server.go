package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"eiga/internal/auth"
	"eiga/internal/config"
	"eiga/internal/database"
	"eiga/internal/plugin"
	"eiga/internal/scanner"
)

const maxJSONBodyBytes = 1 << 20 // 1 MiB

// Server handles HTTP API, streaming, and frontend requests.
type Server struct {
	Config  *config.Config
	DB      *database.DB
	Auth    *auth.Service
	Scanner *scanner.Scanner
	Plugins *plugin.Manager
	Router  *http.ServeMux

	handler http.Handler
}

// NewServer creates a Server with auth, media, and plugin routes and middleware configured.
func NewServer(cfg *config.Config, db *database.DB, authService *auth.Service) *Server {
	pluginsMgr := plugin.NewManager(cfg.ResolvePath(cfg.Plugins.Directory), cfg.Plugins.Enabled)
	_ = pluginsMgr.LoadPlugins()

	sc := scanner.NewScanner(db, cfg.Libraries)
	sc.SetHookDispatcher(pluginsMgr)

	s := &Server{
		Config:  cfg,
		DB:      db,
		Auth:    authService,
		Scanner: sc,
		Plugins: pluginsMgr,
		Router:  http.NewServeMux(),
	}

	s.registerAuthRoutes()
	s.registerMediaRoutes()
	s.registerPluginRoutes()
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
