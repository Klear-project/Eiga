package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"eiga/internal/auth"
	"eiga/internal/library"
)

type Server struct {
	lib      library.Library
	roots    map[string]string
	cacheDir string
	store    *auth.Store
	mux      *http.ServeMux
	remuxMu  sync.Mutex
	checked  map[string]string
}

func New(lib library.Library, roots map[string]string, cacheDir string, store *auth.Store) http.Handler {
	s := &Server{
		lib:      lib,
		roots:    roots,
		cacheDir: cacheDir,
		store:    store,
		mux:      http.NewServeMux(),
		checked:  make(map[string]string),
	}
	s.routes()
	return s.mux
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/auth/status", s.authStatus)
	s.mux.HandleFunc("/api/auth/me", s.authMe)
	s.mux.HandleFunc("/api/auth/login", s.login)
	s.mux.HandleFunc("/api/auth/logout", s.logout)
	s.mux.HandleFunc("/api/auth/register", s.register)
	s.mux.HandleFunc("/api/progress", s.progress)
	s.mux.HandleFunc("/api/history", s.history)
	s.mux.HandleFunc("/api/library", s.requireAuth(s.libraryHandler))
	s.mux.HandleFunc("/api/items/", s.requireAuth(s.itemHandler))
	s.mux.HandleFunc("/media/", s.requireAuth(s.media))
	s.mux.Handle("/", http.FileServer(http.Dir("./web")))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.store.UserFromRequest(r); !ok {
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) currentUser(r *http.Request) (auth.User, bool) {
	return s.store.UserFromRequest(r)
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	n, err := s.store.UserCount()
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"setup_required": n == 0})
}

func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	u, ok := s.currentUser(r)
	if !ok {
		http.Error(w, "not authenticated", http.StatusUnauthorized)
		return
	}
	writeJSON(w, u)
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var c credentials
	if err := decodeJSON(r, &c); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	u, err := s.store.Authenticate(c.Username, c.Password)
	if err != nil {
		http.Error(w, "invalid username or password", http.StatusUnauthorized)
		return
	}
	token, err := s.store.CreateSession(u.ID)
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}
	auth.SetSessionCookie(w, token)
	writeJSON(w, u)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var c credentials
	if err := decodeJSON(r, &c); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	u, err := s.store.CreateUser(c.Username, c.Password)
	if err != nil {
		status := http.StatusBadRequest
		if err == auth.ErrUsernameTaken {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	token, err := s.store.CreateSession(u.ID)
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}
	auth.SetSessionCookie(w, token)
	writeJSON(w, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if c, err := r.Cookie("eiga_session"); err == nil {
		_ = s.store.DeleteSession(c.Value)
	}
	auth.ClearSessionCookie(w)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) progress(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	switch r.Method {
	case http.MethodGet:
		p, err := s.store.Progress(u.ID)
		if err != nil {
			http.Error(w, "database error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, p)
	case http.MethodPut, http.MethodPost:
		var p auth.Progress
		if err := decodeJSON(r, &p); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := s.store.SaveProgress(u.ID, p); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	items, err := s.store.History(u.ID, 200)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, items)
}

func (s *Server) libraryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.lib)
}

func (s *Server) itemHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/items/")
	for _, item := range s.lib.AllItems() {
		if item.ID == id {
			writeJSON(w, item)
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) media(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/media/")
	rel = strings.ReplaceAll(rel, "\\", "/")
	cat, subRel, ok := strings.Cut(rel, "/")
	if !ok || subRel == "" {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	rootDir := s.roots[cat]
	if rootDir == "" {
		http.NotFound(w, r)
		return
	}

	full := filepath.Join(rootDir, filepath.FromSlash(subRel))
	cleanRoot, err := filepath.Abs(rootDir)
	if err != nil {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	cleanFull, err := filepath.Abs(full)
	if err != nil || (cleanFull != cleanRoot && !strings.HasPrefix(cleanFull, cleanRoot+string(os.PathSeparator))) {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}

	info, err := os.Stat(cleanFull)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if info.IsDir() {
		http.Error(w, "not a media file", http.StatusBadRequest)
		return
	}
	servePath := cleanFull
	if strings.EqualFold(filepath.Ext(cleanFull), ".mp4") {
		var err error
		servePath, err = s.ensureBrowserMP4(cleanFull)
		if err != nil {
			http.Error(w, fmt.Sprintf("media preparation failed: %v", err), http.StatusInternalServerError)
			return
		}
	}
	http.ServeFile(w, r, servePath)
}

func (s *Server) ensureBrowserMP4(path string) (string, error) {
	s.remuxMu.Lock()
	defer s.remuxMu.Unlock()

	if cached, ok := s.checked[path]; ok {
		return cached, nil
	}

	container, err := probeFormat(path)
	if err != nil {
		return "", fmt.Errorf("ffprobe %q: %w", path, err)
	}
	if container != "mpegts" {
		s.checked[path] = path
		return path, nil
	}

	cachePath := s.cachePath(path)
	if _, err := os.Stat(cachePath); err == nil {
		if container, err := probeFormat(cachePath); err == nil && container == "mov,mp4,m4a,3gp,3g2,mj2" {
			s.checked[path] = cachePath
			return cachePath, nil
		}
		_ = os.Remove(cachePath)
	}

	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		return "", fmt.Errorf("create remux cache: %w", err)
	}
	if err := remuxMPEGTS(path, cachePath); err != nil {
		return "", fmt.Errorf("remux %q: %w", path, err)
	}
	container, err = probeFormat(cachePath)
	if err != nil {
		_ = os.Remove(cachePath)
		return "", fmt.Errorf("verify %q: %w", cachePath, err)
	}
	if container != "mov,mp4,m4a,3gp,3g2,mj2" {
		_ = os.Remove(cachePath)
		return "", fmt.Errorf("remux completed but container is %q", container)
	}
	s.checked[path] = cachePath
	return cachePath, nil
}

func (s *Server) cachePath(path string) string {
	sum := sha256.Sum256([]byte(path))
	name := hex.EncodeToString(sum[:]) + ".mp4"
	return filepath.Join(s.cacheDir, name)
}

func toolPath(name string) string {
	if p := os.Getenv("EIGA_" + strings.ToUpper(name)); p != "" {
		return p
	}
	return name
}

func probeFormat(path string) (string, error) {
	cmd := exec.Command(toolPath("ffprobe"), "-v", "error", "-show_entries", "format=format_name", "-of", "default=noprint_wrappers=1:nokey=1", path)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func remuxMPEGTS(inputPath, outputPath string) error {
	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".eiga-remux-*.mp4")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	defer os.Remove(tmpPath)

	cmd := exec.Command(toolPath("ffmpeg"), "-hide_banner", "-loglevel", "error", "-y", "-i", inputPath, "-map", "0:v:0", "-map", "0:a:0?", "-c", "copy", "-movflags", "+faststart", tmpPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if err := os.Rename(tmpPath, outputPath); err != nil {
		return err
	}
	return nil
}
