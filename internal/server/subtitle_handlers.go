package server

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/subtitles"
)

func (s *Server) searchSubtitles(w http.ResponseWriter, r *http.Request) {
	mediaPath := strings.TrimSpace(r.URL.Query().Get("path"))
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	language := strings.TrimSpace(r.URL.Query().Get("language"))
	provider := strings.TrimSpace(r.URL.Query().Get("provider"))

	if language == "" && len(s.Config.Subtitles.DefaultLanguages) > 0 {
		language = s.Config.Subtitles.DefaultLanguages[0]
	}

	var movieHash string
	if mediaPath != "" {
		absPath, err := s.resolveMediaPath(mediaPath)
		if err != nil {
			writeError(w, http.StatusNotFound, "media not found")
			return
		}
		if query == "" {
			query = deriveTitleQuery(mediaPath)
		}
		if h, err := subtitles.OpenSubtitlesHash(absPath); err == nil {
			movieHash = h
		}
	}

	if query == "" && movieHash == "" {
		writeError(w, http.StatusBadRequest, "missing query or path")
		return
	}

	var providers []string
	if provider != "" && !strings.EqualFold(provider, "all") {
		for _, p := range strings.Split(provider, ",") {
			if p = strings.TrimSpace(p); p != "" {
				providers = append(providers, p)
			}
		}
	}

	results, warnings := s.Subtitles.Search(r.Context(), subtitles.SearchQuery{
		Query:     query,
		Language:  language,
		MovieHash: movieHash,
		Providers: providers,
	})
	if results == nil {
		results = []subtitles.SearchResult{}
	}
	if warnings == nil {
		warnings = []string{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"results":   results,
		"warnings":  warnings,
		"providers": s.Subtitles.EnabledProviders(),
	})
}

type downloadSubtitleRequest struct {
	MediaPath string `json:"media_path"`
	Provider  string `json:"provider"`
	ID        string `json:"id"`
	Language  string `json:"language"`
}

func (s *Server) downloadSubtitle(w http.ResponseWriter, r *http.Request) {
	var req downloadSubtitleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	req.MediaPath = strings.TrimSpace(req.MediaPath)
	req.Provider = strings.TrimSpace(req.Provider)
	req.ID = strings.TrimSpace(req.ID)
	req.Language = strings.TrimSpace(req.Language)

	if req.MediaPath == "" || req.Provider == "" || req.ID == "" {
		writeError(w, http.StatusBadRequest, "media_path, provider, and id are required")
		return
	}

	absPath, err := s.resolveMediaPath(req.MediaPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "media not found")
		return
	}

	dl, err := s.Subtitles.Download(r.Context(), req.Provider, req.ID, req.Language)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, subtitles.ErrProviderNotConfigured) {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}

	lang := dl.Language
	if lang == "" {
		lang = req.Language
	}
	cacheDir := s.Library.SubtitleCacheDir()
	if cacheDir == "" && s.Config.Subtitles.CachePath != "" {
		cacheDir = s.Config.ResolvePath(s.Config.Subtitles.CachePath)
	}

	sub, usedCache, err := library.SaveSubtitle(absPath, req.MediaPath, cacheDir, lang, dl.Format, dl.Data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save subtitle: "+err.Error())
		return
	}

	_, _ = s.Library.Rescan()

	writeJSON(w, http.StatusCreated, map[string]any{
		"subtitle": sub,
		"cached":   usedCache,
	})
}

func deriveTitleQuery(mediaPath string) string {
	base := filepath.Base(mediaPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	replacer := strings.NewReplacer(".", " ", "_", " ")
	return strings.TrimSpace(replacer.Replace(stem))
}
