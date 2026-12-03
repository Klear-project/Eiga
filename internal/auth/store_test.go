package auth_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
)

func TestStore_AdminAndRegistrationGate(t *testing.T) {
	store, err := auth.OpenWithSecret(filepath.Join(t.TempDir(), "test.db"), "secret-key")
	if err != nil {
		t.Fatalf("OpenWithSecret: %v", err)
	}
	defer store.Close()

	// First user becomes admin regardless of allowRegistration flag.
	admin, err := store.CreateUserChecked("alice", "password123", false, false)
	if err != nil {
		t.Fatalf("first user failed: %v", err)
	}
	if !admin.IsAdmin {
		t.Fatal("expected first user to be admin")
	}

	// Second user blocked when allowRegistration=false and requester is not admin.
	if _, err := store.CreateUserChecked("bob", "password123", false, false); !errors.Is(err, auth.ErrRegistrationDisabled) {
		t.Fatalf("expected ErrRegistrationDisabled, got %v", err)
	}

	// Allowed when allowRegistration=true or requesterIsAdmin=true.
	bob, err := store.CreateUserChecked("bob", "password123", false, true)
	if err != nil {
		t.Fatalf("admin-created user failed: %v", err)
	}
	if bob.IsAdmin {
		t.Fatal("expected subsequent user not to be admin")
	}
}

func TestStore_StreamTokens(t *testing.T) {
	store, err := auth.OpenWithSecret(filepath.Join(t.TempDir(), "test.db"), "secret-key")
	if err != nil {
		t.Fatalf("OpenWithSecret: %v", err)
	}
	defer store.Close()

	mediaPath := "movies/Title: Part 1/movie.mp4"
	tok, err := store.GenerateStreamToken(42, mediaPath, time.Hour)
	if err != nil {
		t.Fatalf("GenerateStreamToken: %v", err)
	}

	uid, err := store.ValidateStreamToken(tok, mediaPath)
	if err != nil || uid != 42 {
		t.Fatalf("ValidateStreamToken = (%d, %v), want (42, nil)", uid, err)
	}

	if _, err := store.ValidateStreamToken(tok, "movies/other.mp4"); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for mismatched path, got %v", err)
	}

	expiredTok, err := store.GenerateStreamToken(42, mediaPath, -time.Second)
	if err != nil {
		t.Fatalf("GenerateStreamToken expired: %v", err)
	}
	if _, err := store.ValidateStreamToken(expiredTok, mediaPath); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for expired token, got %v", err)
	}
}
