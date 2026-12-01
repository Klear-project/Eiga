package server

import (
	"errors"
	"net/http"

	"github.com/Klear-project/Eiga/internal/auth"
)

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) registerAuthRoutes() {
	s.Router.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.Router.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	s.Router.HandleFunc("POST /api/auth/register", s.handleAuthRegister)
	s.Router.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.Router.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	s.Router.HandleFunc("GET /api/auth/me", s.RequireAuth(s.handleAuthMe))
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	hasUsers, err := s.Auth.HasUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check auth status")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"has_users": hasUsers})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, sess, err := s.Auth.SetupAdmin(req.Username, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, auth.ErrAlreadySetup):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to create admin user")
		}
		return
	}

	SetSessionCookie(w, sess.Token, sess.ExpiresAt, isRequestSecure(r))
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) handleAuthRegister(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, sess, err := s.Auth.Register(req.Username, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, auth.ErrUserExists):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to register user")
		}
		return
	}

	SetSessionCookie(w, sess.Token, sess.ExpiresAt, isRequestSecure(r))
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	user, sess, err := s.Auth.Login(req.Username, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeError(w, http.StatusUnauthorized, "invalid username or password")
			return
		}
		writeError(w, http.StatusInternalServerError, "login failed")
		return
	}

	SetSessionCookie(w, sess.Token, sess.ExpiresAt, isRequestSecure(r))
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		if err := s.Auth.Logout(cookie.Value); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to logout")
			return
		}
	}

	ClearSessionCookie(w, isRequestSecure(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}
