package server

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/Klear-project/Eiga/internal/progress"
)

type saveProgressRequest struct {
	MediaID  string  `json:"media_id"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Event    string  `json:"event"`
}

type progressItemResponse struct {
	Media     mediaItemResponse `json:"media"`
	Position  float64           `json:"position"`
	Duration  float64           `json:"duration"`
	Completed bool              `json:"completed"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func (s *Server) registerProgressRoutes() {
	s.Router.HandleFunc("GET /api/progress", s.RequireAuth(s.handleGetProgress))
	s.Router.HandleFunc("POST /api/progress", s.RequireAuth(s.handleSaveProgress))
	s.Router.HandleFunc("GET /api/history", s.RequireAuth(s.handleGetHistory))
	s.Router.HandleFunc("GET /api/media/{id}/next-episode", s.RequireAuth(s.handleGetNextEpisode))
}

func (s *Server) handleGetProgress(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFromContext(r.Context())

	cw, err := s.Progress.GetContinueWatching(user.ID, 20)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load continue watching")
		return
	}

	recent, err := s.Progress.GetRecentlyAdded(user.ID, 24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recently added")
		return
	}

	cwResp := make([]progressItemResponse, 0, len(cw))
	for _, item := range cw {
		if !s.isLibraryEnabled(item.MediaItem.LibraryID) {
			continue
		}
		cwResp = append(cwResp, toProgressItemResponse(item))
	}

	recentResp := make([]mediaItemResponse, 0, len(recent))
	for _, item := range recent {
		if !s.isLibraryEnabled(item.LibraryID) {
			continue
		}
		recentResp = append(recentResp, toMediaItemResponse(item))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"continue_watching": cwResp,
		"recently_added":    recentResp,
	})
}

func (s *Server) handleSaveProgress(w http.ResponseWriter, r *http.Request) {
	var req saveProgressRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.MediaID == "" {
		writeError(w, http.StatusBadRequest, "media_id is required")
		return
	}

	user, _ := UserFromContext(r.Context())
	if req.Event == "start" {
		s.Progress.DispatchPlaybackStart(user.ID, req.MediaID)
	}

	if err := s.Progress.SaveProgress(user.ID, req.MediaID, req.Position, req.Duration); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "media item not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save progress")
		return
	}

	saved, _ := s.Progress.GetProgress(user.ID, req.MediaID)
	completed := saved != nil && saved.Completed
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"completed": completed,
	})
}

func (s *Server) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFromContext(r.Context())

	history, err := s.Progress.GetHistory(user.ID, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load watch history")
		return
	}

	resp := make([]progressItemResponse, 0, len(history))
	for _, item := range history {
		if !s.isLibraryEnabled(item.MediaItem.LibraryID) {
			continue
		}
		resp = append(resp, toProgressItemResponse(item))
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": resp})
}

func (s *Server) handleGetNextEpisode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	next, err := s.Progress.GetNextEpisode(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve next episode")
		return
	}
	if next == nil || !s.isLibraryEnabled(next.LibraryID) {
		writeJSON(w, http.StatusOK, map[string]any{"next_episode": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"next_episode": toMediaItemResponse(*next),
	})
}

func (s *Server) isLibraryEnabled(libID string) bool {
	lib, ok := s.Config.Libraries[libID]
	return ok && lib.Enabled
}

func toProgressItemResponse(p progress.ProgressItem) progressItemResponse {
	return progressItemResponse{
		Media:     toMediaItemResponse(p.MediaItem),
		Position:  p.Position,
		Duration:  p.Duration,
		Completed: p.Completed,
		UpdatedAt: p.UpdatedAt,
	}
}
