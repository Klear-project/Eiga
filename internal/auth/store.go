package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

const sessionCookie = "eiga_session"
const sessionLifetime = 30 * 24 * time.Hour

var (
	ErrInvalidCredentials   = errors.New("invalid username or password")
	ErrUserExists           = errors.New("username already exists")
	ErrUnauthorized         = errors.New("unauthorized")
	ErrInvalidInput         = errors.New("invalid input")
	ErrRegistrationDisabled = errors.New("registration is disabled")
)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"is_admin"`
}

type Progress struct {
	MediaPath       string  `json:"media_path"`
	PositionSeconds float64 `json:"position_seconds"`
	DurationSeconds float64 `json:"duration_seconds"`
	LastWatched     string  `json:"last_watched"`
	Completed       bool    `json:"completed"`
}

type Store struct {
	db          *sql.DB
	tokenSecret []byte
}

func Open(path string) (*Store, error) {
	return OpenWithSecret(path, "")
}

func OpenWithSecret(path, tokenSecret string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if _, err := db.Exec(`PRAGMA foreign_keys = ON; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		db.Close()
		return nil, err
	}

	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}

	var secret []byte
	if tokenSecret != "" {
		secret = []byte(tokenSecret)
	} else {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			db.Close()
			return nil, err
		}
	}

	return &Store{db: db, tokenSecret: secret}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func migrate(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT NOT NULL,
    is_admin INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS watch_progress (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_path TEXT NOT NULL,
    position_seconds REAL NOT NULL DEFAULT 0,
    duration_seconds REAL NOT NULL DEFAULT 0,
    last_watched TEXT NOT NULL,
    completed INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(user_id, media_path)
);
CREATE INDEX IF NOT EXISTS idx_progress_recent ON watch_progress(user_id, last_watched DESC);
`)
	if err != nil {
		return err
	}

	// Ensure existing DBs from pre-admin schema gain the is_admin column.
	rows, err := db.Query(`PRAGMA table_info(users)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	hasAdmin := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == "is_admin" {
			hasAdmin = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !hasAdmin {
		if _, err := db.Exec(`ALTER TABLE users ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UserCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(username, password string) (User, error) {
	return s.CreateUserChecked(username, password, true, false)
}

// CreateUserChecked creates a user atomically. The first user in the database is
// promoted to admin. Subsequent users require allowRegistration or requesterIsAdmin.
func (s *Store) CreateUserChecked(username, password string, allowRegistration, requesterIsAdmin bool) (User, error) {
	username = strings.TrimSpace(username)
	if len(username) < 2 || len(username) > 32 || len(password) < 6 || len(password) > 128 {
		return User{}, errors.New("username must be 2-32 characters and password must be 6-128 characters")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return User{}, err
	}
	if count > 0 && !allowRegistration && !requesterIsAdmin {
		return User{}, ErrRegistrationDisabled
	}

	isAdmin := 0
	if count == 0 {
		isAdmin = 1
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := tx.Exec(`INSERT INTO users(username, password_hash, is_admin, created_at) VALUES(?,?,?,?)`, username, string(hash), isAdmin, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return User{}, ErrUserExists
		}
		return User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, IsAdmin: isAdmin == 1}, nil
}

func (s *Store) Authenticate(username, password string) (User, error) {
	var u User
	var hash string
	var isAdmin int
	err := s.db.QueryRow(`SELECT id, username, password_hash, is_admin FROM users WHERE username = ?`, strings.TrimSpace(username)).Scan(&u.ID, &u.Username, &hash, &isAdmin)
	if err != nil {
		return User{}, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return User{}, ErrInvalidCredentials
	}
	u.IsAdmin = isAdmin != 0
	return u, nil
}

func (s *Store) UserByID(id int64) (User, bool) {
	var u User
	var isAdmin int
	err := s.db.QueryRow(`SELECT id, username, is_admin FROM users WHERE id = ?`, id).Scan(&u.ID, &u.Username, &isAdmin)
	if err != nil {
		return User{}, false
	}
	u.IsAdmin = isAdmin != 0
	return u, true
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func (s *Store) CreateSession(userID int64) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	expires := time.Now().UTC().Add(sessionLifetime).Format(time.RFC3339)
	_, err = s.db.Exec(`INSERT INTO sessions(token_hash, user_id, expires_at) VALUES(?,?,?)`, hashToken(token), userID, expires)
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Store) DeleteSession(token string) error {
	if token == "" {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

func (s *Store) UserFromRequest(r *http.Request) (User, bool) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || cookie.Value == "" {
		return User{}, false
	}

	var u User
	var isAdmin int
	var expires string
	err = s.db.QueryRow(`
SELECT u.id, u.username, u.is_admin, se.expires_at
FROM sessions se JOIN users u ON u.id = se.user_id
WHERE se.token_hash = ?`, hashToken(cookie.Value)).Scan(&u.ID, &u.Username, &isAdmin, &expires)
	if err != nil {
		return User{}, false
	}

	exp, err := time.Parse(time.RFC3339, expires)
	if err != nil || !exp.After(time.Now().UTC()) {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(cookie.Value))
		return User{}, false
	}
	u.IsAdmin = isAdmin != 0
	return u, true
}

func SetSessionCookie(w http.ResponseWriter, token string, secure ...bool) {
	isSecure := len(secure) > 0 && secure[0]
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionLifetime.Seconds()),
	})
}

func ClearSessionCookie(w http.ResponseWriter, secure ...bool) {
	isSecure := len(secure) > 0 && secure[0]
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *Store) SaveProgress(userID int64, p Progress) error {
	p.MediaPath = strings.TrimSpace(p.MediaPath)
	if p.MediaPath == "" || p.PositionSeconds < 0 || p.DurationSeconds < 0 {
		return errors.New("invalid progress")
	}
	completed := 0
	if p.Completed || (p.DurationSeconds > 0 && p.PositionSeconds >= p.DurationSeconds*0.9) {
		completed = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`
INSERT INTO watch_progress(user_id, media_path, position_seconds, duration_seconds, last_watched, completed)
VALUES(?,?,?,?,?,?)
ON CONFLICT(user_id, media_path) DO UPDATE SET
    position_seconds=excluded.position_seconds,
    duration_seconds=excluded.duration_seconds,
    last_watched=excluded.last_watched,
    completed=excluded.completed
`, userID, p.MediaPath, p.PositionSeconds, p.DurationSeconds, now, completed)
	return err
}

func (s *Store) Progress(userID int64) (map[string]Progress, error) {
	rows, err := s.db.Query(`SELECT media_path, position_seconds, duration_seconds, last_watched, completed FROM watch_progress WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]Progress)
	for rows.Next() {
		var p Progress
		var completed int
		if err := rows.Scan(&p.MediaPath, &p.PositionSeconds, &p.DurationSeconds, &p.LastWatched, &completed); err != nil {
			return nil, err
		}
		p.Completed = completed != 0
		out[p.MediaPath] = p
	}
	return out, rows.Err()
}

func (s *Store) History(userID int64, limit int) ([]Progress, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT media_path, position_seconds, duration_seconds, last_watched, completed FROM watch_progress WHERE user_id = ? ORDER BY last_watched DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Progress
	for rows.Next() {
		var p Progress
		var completed int
		if err := rows.Scan(&p.MediaPath, &p.PositionSeconds, &p.DurationSeconds, &p.LastWatched, &completed); err != nil {
			return nil, err
		}
		p.Completed = completed != 0
		out = append(out, p)
	}
	return out, rows.Err()
}
