package auth_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/database"
)

func setupTestDB(t *testing.T) *database.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "auth_test.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAuth_SetupAdmin(t *testing.T) {
	db := setupTestDB(t)
	svc := auth.NewService(db, "test-secret")

	has, err := svc.HasUsers()
	if err != nil {
		t.Fatalf("HasUsers failed: %v", err)
	}
	if has {
		t.Fatal("expected HasUsers to be false on fresh db")
	}

	user, sess, err := svc.SetupAdmin("admin", "supersecret")
	if err != nil {
		t.Fatalf("SetupAdmin failed: %v", err)
	}
	if user.Username != "admin" || !user.IsAdmin {
		t.Errorf("unexpected admin user: %+v", user)
	}
	if sess.Token == "" || sess.UserID != user.ID {
		t.Errorf("unexpected session: %+v", sess)
	}

	has, err = svc.HasUsers()
	if err != nil {
		t.Fatalf("HasUsers after setup failed: %v", err)
	}
	if !has {
		t.Fatal("expected HasUsers to be true after setup")
	}

	// Second SetupAdmin call must fail.
	_, _, err = svc.SetupAdmin("admin2", "supersecret")
	if !errors.Is(err, auth.ErrAlreadySetup) {
		t.Errorf("expected ErrAlreadySetup, got %v", err)
	}
}

func TestAuth_Login_Success_And_Failure(t *testing.T) {
	db := setupTestDB(t)
	svc := auth.NewService(db, "test-secret")

	if _, _, err := svc.SetupAdmin("alice", "correct-password"); err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}

	// Register regular user.
	bob, _, err := svc.Register("bob", "bob-password")
	if err != nil {
		t.Fatalf("Register bob: %v", err)
	}
	if bob.IsAdmin {
		t.Error("expected registered user not to be admin")
	}

	// Duplicate registration fails.
	if _, _, err := svc.Register("bob", "other-password"); !errors.Is(err, auth.ErrUserExists) {
		t.Errorf("expected ErrUserExists, got %v", err)
	}

	// Valid login.
	user, sess, err := svc.Login("alice", "correct-password")
	if err != nil {
		t.Fatalf("Login valid failed: %v", err)
	}
	if user.Username != "alice" || sess.Token == "" {
		t.Errorf("unexpected login result: user=%+v sess=%+v", user, sess)
	}

	// Wrong password.
	if _, _, err := svc.Login("alice", "wrong-password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("expected ErrInvalidCredentials for wrong password, got %v", err)
	}

	// Unknown user.
	if _, _, err := svc.Login("charlie", "correct-password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("expected ErrInvalidCredentials for unknown user, got %v", err)
	}
}

func TestAuth_Session_Validation_And_Expiry(t *testing.T) {
	db := setupTestDB(t)
	svc := auth.NewService(db, "test-secret")

	user, sess, err := svc.SetupAdmin("alice", "password123")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}

	// Valid session resolves to user.
	gotUser, err := svc.ValidateSession(sess.Token)
	if err != nil {
		t.Fatalf("ValidateSession failed: %v", err)
	}
	if gotUser.ID != user.ID || gotUser.Username != "alice" {
		t.Errorf("unexpected user from ValidateSession: %+v", gotUser)
	}

	// Ensure plaintext token is NOT stored in sessions table.
	var storedHash string
	if err := db.QueryRow(`SELECT token_hash FROM sessions WHERE id = ?`, sess.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query session token_hash: %v", err)
	}
	if storedHash == sess.Token {
		t.Fatal("session token must be hashed in database, not stored in plaintext")
	}

	// Logout invalidates session.
	if err := svc.Logout(sess.Token); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := svc.ValidateSession(sess.Token); !errors.Is(err, auth.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized after logout, got %v", err)
	}

	// Expired session fails validation.
	_, sess2, err := svc.Login("alice", "password123")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	past := time.Now().UTC().Add(-1 * time.Hour)
	if _, err := db.Exec(`UPDATE sessions SET expires_at = ? WHERE id = ?`, past, sess2.ID); err != nil {
		t.Fatalf("expire session in db: %v", err)
	}
	if _, err := svc.ValidateSession(sess2.Token); !errors.Is(err, auth.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized for expired session, got %v", err)
	}
}

func TestAuth_EphemeralStreamTokens(t *testing.T) {
	db := setupTestDB(t)
	svc := auth.NewService(db, "stream-secret")

	tok, err := svc.GenerateStreamToken("user-1", "media-abc", 5*time.Minute)
	if err != nil {
		t.Fatalf("GenerateStreamToken failed: %v", err)
	}

	uid, err := svc.ValidateStreamToken(tok, "media-abc")
	if err != nil {
		t.Fatalf("ValidateStreamToken failed: %v", err)
	}
	if uid != "user-1" {
		t.Errorf("expected user-1, got %q", uid)
	}

	// Wrong media ID rejected.
	if _, err := svc.ValidateStreamToken(tok, "media-xyz"); !errors.Is(err, auth.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized for wrong mediaID, got %v", err)
	}

	// Tampered token rejected.
	if _, err := svc.ValidateStreamToken(tok+"tamper", "media-abc"); !errors.Is(err, auth.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized for tampered token, got %v", err)
	}

	// Expired token rejected.
	expiredTok, err := svc.GenerateStreamToken("user-1", "media-abc", -1*time.Second)
	if err != nil {
		t.Fatalf("GenerateStreamToken expired failed: %v", err)
	}
	if _, err := svc.ValidateStreamToken(expiredTok, "media-abc"); !errors.Is(err, auth.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized for expired token, got %v", err)
	}
}
