package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/Klear-project/Eiga/web"
)

func (s *Server) registerStaticRoutes() {
	indexBytes, err := fs.ReadFile(web.Assets, "index.html")
	if err != nil {
		return
	}
	fileServer := http.FileServer(http.FS(web.Assets))

	s.Router.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		// Never serve SPA HTML for unknown API or media endpoints.
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/media/") {
			http.NotFound(w, r)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			serveIndexHTML(w, indexBytes)
			return
		}

		if info, err := fs.Stat(web.Assets, cleanPath); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}

		serveIndexHTML(w, indexBytes)
	})
}

func serveIndexHTML(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
