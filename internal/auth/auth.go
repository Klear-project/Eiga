package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Klear-project/Eiga/internal/database"
)

const sessionDuration = 30 * 24 * time.Hour

var (
	ErrUnauthorized       = errors.New("unauthorized")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUserExists         = errors.New("username already exists")
	ErrAlreadySetup       = errors.New("admin user already exists")
	ErrInvalidInput       = errors.New("invalid username or password")
)

type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	IsAdmin   bool      `json:"is_admin"`
	CreatedAt time.Time `json:"created_at"`
}

type Session struct {
	ID        string
	UserID    string
	Token     string // plaintext token returned on creation
	ExpiresAt time.Time
}

type Service struct {
	db          *database.DB
	tokenSecret []byte
}

// NewService creates a new authentication service backed by db.
// If tokenSecret is empty, an ephemeral random secret is generated.
func NewService(db *database.DB, tokenSecret string) *Service {
	var secret []byte
	if tokenSecret != "" {
		secret = []byte(tokenSecret)
	} else {
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
	}
	return &Service{
		db:          db,
		tokenSecret: secret,
	}
}

// HasUsers reports whether at least one user account exists.
func (s *Service) HasUsers() (bool, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, fmt.Errorf("count users: %w", err)
	}
	return count > 0, nil
}

// SetupAdmin creates the initial administrator account if no users exist yet.
func (s *Service) SetupAdmin(username, password string) (*User, *Session, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, nil, ErrInvalidInput
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, nil, fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin setup tx: %w", err)
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return nil, nil, fmt.Errorf("count users: %w", err)
	}
	if count > 0 {
		return nil, nil, ErrAlreadySetup
	}

	user, sess, err := insertUserAndSession(tx, username, string(hash), true)
	if err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit setup tx: %w", err)
	}
	return user, sess, nil
}

// Register creates a standard (non-admin) user account and returns a session.
func (s *Service) Register(username, password string) (*User, *Session, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, nil, ErrInvalidInput
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, nil, fmt.Errorf("hash password: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin register tx: %w", err)
	}
	defer tx.Rollback()

	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE username = ?`, username).Scan(&existing); err != nil {
		return nil, nil, fmt.Errorf("check existing user: %w", err)
	}
	if existing > 0 {
		return nil, nil, ErrUserExists
	}

	user, sess, err := insertUserAndSession(tx, username, string(hash), false)
	if err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit register tx: %w", err)
	}
	return user, sess, nil
}

// Login verifies credentials and creates a new session.
func (s *Service) Login(username, password string) (*User, *Session, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, nil, ErrInvalidCredentials
	}

	var user User
	var passwordHash string
	err := s.db.QueryRow(
		`SELECT id, username, password_hash, is_admin, created_at FROM users WHERE username = ?`,
		username,
	).Scan(&user.ID, &user.Username, &passwordHash, &user.IsAdmin, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, nil, fmt.Errorf("query user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		return nil, nil, ErrInvalidCredentials
	}

	sess, err := createSession(s.db, user.ID)
	if err != nil {
		return nil, nil, err
	}
	return &user, sess, nil
}

// Logout invalidates the session associated with sessionToken.
func (s *Service) Logout(sessionToken string) error {
	if sessionToken == "" {
		return nil
	}
	tokenHash := hashToken(sessionToken)
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// ValidateSession verifies a plaintext session token and returns the owning user.
func (s *Service) ValidateSession(sessionToken string) (*User, error) {
	if sessionToken == "" {
		return nil, ErrUnauthorized
	}

	tokenHash := hashToken(sessionToken)
	var user User
	var expiresAt time.Time

	err := s.db.QueryRow(
		`SELECT u.id, u.username, u.is_admin, u.created_at, s.expires_at
		 FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ?`,
		tokenHash,
	).Scan(&user.ID, &user.Username, &user.IsAdmin, &user.CreatedAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, fmt.Errorf("validate session: %w", err)
	}

	if time.Now().UTC().After(expiresAt.UTC()) {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
		return nil, ErrUnauthorized
	}

	return &user, nil
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func insertUserAndSession(tx *sql.Tx, username, passwordHash string, isAdmin bool) (*User, *Session, error) {
	userID, err := randomHex(16)
	if err != nil {
		return nil, nil, fmt.Errorf("generate user id: %w", err)
	}
	now := time.Now().UTC()
	if _, err := tx.Exec(
		`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, username, passwordHash, isAdmin, now,
	); err != nil {
		if strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
			return nil, nil, ErrUserExists
		}
		return nil, nil, fmt.Errorf("insert user: %w", err)
	}

	sess, err := createSession(tx, userID)
	if err != nil {
		return nil, nil, err
	}

	user := &User{
		ID:        userID,
		Username:  username,
		IsAdmin:   isAdmin,
		CreatedAt: now,
	}
	return user, sess, nil
}

func createSession(ex execer, userID string) (*Session, error) {
	sessID, err := randomHex(16)
	if err != nil {
		return nil, fmt.Errorf("generate session id: %w", err)
	}
	token, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}

	now := time.Now().UTC()
	expiresAt := now.Add(sessionDuration)
	tokenHash := hashToken(token)

	if _, err := ex.Exec(
		`INSERT INTO sessions (id, user_id, token_hash, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
		sessID, userID, tokenHash, expiresAt, now,
	); err != nil {
		return nil, fmt.Errorf("insert session: %w", err)
	}

	return &Session{
		ID:        sessID,
		UserID:    userID,
		Token:     token,
		ExpiresAt: expiresAt,
	}, nil
}

func randomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
