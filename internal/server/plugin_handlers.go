package server

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Klear-project/Eiga/internal/plugin"
)

type pluginClientResponse struct {
	ScriptURL string `json:"script_url,omitempty"`
	StyleURL  string `json:"style_url,omitempty"`
}

type pluginResponse struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Version     string               `json:"version"`
	Description string               `json:"description,omitempty"`
	Hooks       []string             `json:"hooks,omitempty"`
	Client      pluginClientResponse `json:"client"`
}

func (s *Server) registerPluginRoutes() {
	s.Router.HandleFunc("GET /api/plugins", s.handleListPlugins)
	s.Router.HandleFunc("GET /api/plugins/{id}/assets/{path...}", s.handlePluginAsset)
	s.Router.HandleFunc("POST /api/plugins/{id}/reload", s.RequireAuth(s.handleReloadPlugins))
}

func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	plugins := s.Plugins.ListPlugins()
	out := make([]pluginResponse, 0, len(plugins))

	for _, p := range plugins {
		var client pluginClientResponse
		if p.Manifest.Client.Script != "" {
			client.ScriptURL = fmt.Sprintf("/api/plugins/%s/assets/%s", p.Manifest.ID, strings.TrimPrefix(p.Manifest.Client.Script, "./"))
		}
		if p.Manifest.Client.Style != "" {
			client.StyleURL = fmt.Sprintf("/api/plugins/%s/assets/%s", p.Manifest.ID, strings.TrimPrefix(p.Manifest.Client.Style, "./"))
		}
		out = append(out, pluginResponse{
			ID:          p.Manifest.ID,
			Name:        p.Manifest.Name,
			Version:     p.Manifest.Version,
			Description: p.Manifest.Description,
			Hooks:       p.Manifest.Hooks,
			Client:      client,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"plugins": out})
}

func (s *Server) handlePluginAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	assetPath := r.PathValue("path")

	p, ok := s.Plugins.GetPlugin(id)
	if !ok {
		writeError(w, http.StatusNotFound, "plugin not found")
		return
	}

	resolved, err := plugin.ResolvePluginPath(p.Dir, assetPath)
	if err != nil {
		writeError(w, http.StatusForbidden, "invalid asset path")
		return
	}

	if strings.EqualFold(filepath.Base(resolved), "manifest.json") {
		writeError(w, http.StatusForbidden, "access denied")
		return
	}

	f, err := os.Open(resolved)
	if err != nil {
		writeError(w, http.StatusNotFound, "asset not found")
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		writeError(w, http.StatusNotFound, "asset not found")
		return
	}

	switch strings.ToLower(filepath.Ext(resolved)) {
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	default:
		if ct := mime.TypeByExtension(filepath.Ext(resolved)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
	}

	http.ServeContent(w, r, filepath.Base(resolved), fi.ModTime(), f)
}

func (s *Server) handleReloadPlugins(w http.ResponseWriter, r *http.Request) {
	if err := s.Plugins.LoadPlugins(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reload plugins")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"count": len(s.Plugins.ListPlugins()),
	})
}
