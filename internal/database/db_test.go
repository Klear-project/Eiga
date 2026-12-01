package database_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/database"
)

func TestDB_OpenAndPragmas(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "eiga.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Errorf("expected journal_mode=wal, got %q", journalMode)
	}

	var foreignKeys int
	if err := db.QueryRow("PRAGMA foreign_keys;").Scan(&foreignKeys); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Errorf("expected foreign_keys=1, got %d", foreignKeys)
	}

	tables := []string{"users", "sessions", "media_items", "watch_progress", "settings"}
	for _, table := range tables {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", table).Scan(&name)
		if err != nil {
			t.Errorf("expected table %q to exist: %v", table, err)
		}
	}

	// Re-opening existing database should be idempotent.
	if err := db.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	db2, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("re-open failed: %v", err)
	}
	defer db2.Close()
}

func TestDB_Constraints(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "constraints.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer db.Close()

	now := time.Now().UTC()
	_, err = db.Exec(
		`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?)`,
		"u1", "alice", "hash1", true, now,
	)
	if err != nil {
		t.Fatalf("insert user u1: %v", err)
	}

	// Duplicate username must fail.
	_, err = db.Exec(
		`INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?, ?)`,
		"u2", "alice", "hash2", false, now,
	)
	if err == nil {
		t.Fatal("expected unique constraint failure on users.username, got nil")
	}

	// Insert media item and watch_progress.
	_, err = db.Exec(
		`INSERT INTO media_items (id, library_id, parent_id, type, title, relative_path, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"m1", "movies", "", "movie", "Test", "Test.mp4", now, now,
	)
	if err != nil {
		t.Fatalf("insert media_item m1: %v", err)
	}

	_, err = db.Exec(
		`INSERT INTO watch_progress (user_id, media_id, position, duration, completed, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"u1", "m1", 10.0, 100.0, false, now,
	)
	if err != nil {
		t.Fatalf("insert watch_progress: %v", err)
	}

	// Duplicate (user_id, media_id) must fail.
	_, err = db.Exec(
		`INSERT INTO watch_progress (user_id, media_id, position, duration, completed, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"u1", "m1", 20.0, 100.0, false, now,
	)
	if err == nil {
		t.Fatal("expected primary key constraint failure on watch_progress, got nil")
	}

	// Foreign key violation on watch_progress must fail.
	_, err = db.Exec(
		`INSERT INTO watch_progress (user_id, media_id, position, duration, completed, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		"missing-user", "m1", 20.0, 100.0, false, now,
	)
	if err == nil {
		t.Fatal("expected foreign key constraint failure on watch_progress, got nil")
	}
}
