package progress_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/progress"
)

type mockHookDispatcher struct {
	calls []string
}

func (m *mockHookDispatcher) DispatchHook(hook string, params any) ([]byte, error) {
	m.calls = append(m.calls, hook)
	return nil, nil
}

func setupProgressEnv(t *testing.T) (*database.DB, *progress.Service, *mockHookDispatcher, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "progress.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	authSvc := auth.NewService(db, "secret")
	user, _, err := authSvc.SetupAdmin("alice", "password123")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	insertItem := func(id, lib, parent, typ, title, rel string, season, ep int) {
		_, err := db.Exec(`
			INSERT INTO media_items (id, library_id, parent_id, type, title, relative_path, season_number, episode_number, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id, lib, parent, typ, title, rel, season, ep, now, now)
		if err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	insertItem("movie1", "movies", "", "movie", "Inception", "Inception.mp4", 0, 0)
	insertItem("show1", "shows", "", "series", "Show One", "Show One", 0, 0)
	insertItem("s1", "shows", "show1", "season", "Season 01", "Show One/Season 01", 1, 0)
	insertItem("s2", "shows", "show1", "season", "Season 02", "Show One/Season 02", 2, 0)
	insertItem("s1e1", "shows", "s1", "episode", "Ep 1", "Show One/Season 01/S01E01.mkv", 1, 1)
	insertItem("s1e2", "shows", "s1", "episode", "Ep 2", "Show One/Season 01/S01E02.mkv", 1, 2)
	insertItem("s1e10", "shows", "s1", "episode", "Ep 10", "Show One/Season 01/S01E10.mkv", 1, 10)
	insertItem("s2e1", "shows", "s2", "episode", "S2 Ep 1", "Show One/Season 02/S02E01.mkv", 2, 1)

	// Second show to verify NextEpisode never crosses into another series
	insertItem("show2", "shows", "", "series", "Show Two", "Show Two", 0, 0)
	insertItem("show2s3", "shows", "show2", "season", "Season 03", "Show Two/Season 03", 3, 0)
	insertItem("show2s3e1", "shows", "show2s3", "episode", "Other Ep", "Show Two/Season 03/S03E01.mkv", 3, 1)

	hooks := &mockHookDispatcher{}
	svc := progress.NewService(db, hooks)
	return db, svc, hooks, user.ID
}

func TestProgress_SaveAndResume(t *testing.T) {
	_, svc, hooks, userID := setupProgressEnv(t)

	if err := svc.SaveProgress(userID, "movie1", 300, 1000); err != nil {
		t.Fatalf("SaveProgress failed: %v", err)
	}

	p, err := svc.GetProgress(userID, "movie1")
	if err != nil {
		t.Fatalf("GetProgress failed: %v", err)
	}
	if p == nil || p.Position != 300 || p.Duration != 1000 || p.Completed {
		t.Fatalf("unexpected progress item: %+v", p)
	}

	cw, err := svc.GetContinueWatching(userID, 10)
	if err != nil {
		t.Fatalf("GetContinueWatching failed: %v", err)
	}
	if len(cw) != 1 || cw[0].MediaItem.ID != "movie1" || cw[0].Position != 300 {
		t.Errorf("unexpected continue watching: %+v", cw)
	}
	if len(hooks.calls) != 0 {
		t.Errorf("expected no playback.finish hook at 30%%, got %v", hooks.calls)
	}
}

func TestProgress_CompletionAt90Percent(t *testing.T) {
	_, svc, hooks, userID := setupProgressEnv(t)

	if err := svc.SaveProgress(userID, "movie1", 905, 1000); err != nil {
		t.Fatalf("SaveProgress failed: %v", err)
	}

	p, err := svc.GetProgress(userID, "movie1")
	if err != nil {
		t.Fatalf("GetProgress failed: %v", err)
	}
	if p == nil || !p.Completed {
		t.Fatalf("expected completed=true at 90.5%%, got %+v", p)
	}

	cw, err := svc.GetContinueWatching(userID, 10)
	if err != nil {
		t.Fatalf("GetContinueWatching failed: %v", err)
	}
	if len(cw) != 0 {
		t.Errorf("expected completed item removed from Continue Watching, got %+v", cw)
	}

	foundFinish := false
	for _, c := range hooks.calls {
		if c == "playback.finish" {
			foundFinish = true
			break
		}
	}
	if !foundFinish {
		t.Errorf("expected playback.finish hook to be dispatched, got %v", hooks.calls)
	}
}

func TestProgress_NextEpisode_SameSeason(t *testing.T) {
	_, svc, _, _ := setupProgressEnv(t)

	next, err := svc.GetNextEpisode("s1e1")
	if err != nil {
		t.Fatalf("GetNextEpisode failed: %v", err)
	}
	if next == nil || next.ID != "s1e2" {
		t.Errorf("expected s1e2, got %+v", next)
	}
}

func TestProgress_NextEpisode_AcrossSeasons(t *testing.T) {
	_, svc, _, _ := setupProgressEnv(t)

	next, err := svc.GetNextEpisode("s1e10")
	if err != nil {
		t.Fatalf("GetNextEpisode failed: %v", err)
	}
	if next == nil || next.ID != "s2e1" {
		t.Errorf("expected s2e1, got %+v", next)
	}
}

func TestProgress_NextEpisode_None(t *testing.T) {
	_, svc, _, _ := setupProgressEnv(t)

	// Standalone movie
	next, err := svc.GetNextEpisode("movie1")
	if err != nil {
		t.Fatalf("GetNextEpisode movie1 failed: %v", err)
	}
	if next != nil {
		t.Errorf("expected nil next episode for movie, got %+v", next)
	}

	// Series finale (must NOT cross into show2's Season 03)
	next, err = svc.GetNextEpisode("s2e1")
	if err != nil {
		t.Fatalf("GetNextEpisode s2e1 failed: %v", err)
	}
	if next != nil {
		t.Errorf("expected nil next episode for finale, got %+v", next)
	}
}
