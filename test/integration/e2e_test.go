package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/server"
)

func TestE2E_FullUserWorkflow(t *testing.T) {
	tmp := t.TempDir()
	moviesDir := filepath.Join(tmp, "Movies")
	showsDir := filepath.Join(tmp, "Shows")

	movieFolder := filepath.Join(moviesDir, "Movie (2020)")
	if err := os.MkdirAll(movieFolder, 0755); err != nil {
		t.Fatal(err)
	}
	moviePayload := bytes.Repeat([]byte("ABCDEFGH"), 64) // 512 bytes
	if err := os.WriteFile(filepath.Join(movieFolder, "Movie.mp4"), moviePayload, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieFolder, "Movie.en.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nSubtitle line\n"), 0644); err != nil {
		t.Fatal(err)
	}

	seasonDir := filepath.Join(showsDir, "Show", "Season 01")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seasonDir, "S01E01.mp4"), []byte("ep1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seasonDir, "S01E02.mp4"), []byte("ep2"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(tmp, "e2e.db")},
		Libraries: map[string]config.LibraryConfig{
			"movies": {Enabled: true, Name: "Movies", Type: "movies", Path: moviesDir},
			"shows":  {Enabled: true, Name: "Shows", Type: "shows", Path: showsDir},
		},
		Media: config.MediaConfig{
			CachePath:       filepath.Join(tmp, "cache"),
			MaxCacheGB:      1,
			DownloadEnabled: true,
			TokenSecret:     "e2e-secret",
		},
	}

	db, err := database.Open(cfg.Database.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	authSvc := auth.NewService(db, cfg.Media.TokenSecret)
	srv := server.NewServer(cfg, db, authSvc)

	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1-2. Scan libraries and verify DB rows
	if err := srv.Scanner.ScanAll(); err != nil {
		t.Fatalf("ScanAll failed: %v", err)
	}
	var totalItems int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_items`).Scan(&totalItems); err != nil {
		t.Fatal(err)
	}
	if totalItems < 5 { // movie + series + season + 2 episodes
		t.Fatalf("expected at least 5 media_items, got %d", totalItems)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	postJSON := func(path string, body any) *http.Response {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "Eiga")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST %s failed: %v", path, err)
		}
		return resp
	}

	// 3. Setup admin user
	resp := postJSON("/api/auth/setup", map[string]string{"username": "admin", "password": "password123"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup expected 201, got %d", resp.StatusCode)
	}

	// 4. Logout and Login -> receive session cookie
	resp = postJSON("/api/auth/logout", map[string]any{})
	resp.Body.Close()
	resp = postJSON("/api/auth/login", map[string]string{"username": "admin", "password": "password123"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login expected 200, got %d", resp.StatusCode)
	}

	movieID := media.GenerateMediaID("movies", "Movie (2020)/Movie.mp4")
	ep1ID := media.GenerateMediaID("shows", "Show/Season 01/S01E01.mp4")
	ep2ID := media.GenerateMediaID("shows", "Show/Season 01/S01E02.mp4")

	// 5. Request Range stream bytes=0-100 -> 206 Partial Content
	rangeReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/media/"+movieID, nil)
	rangeReq.Header.Set("Range", "bytes=0-100")
	rangeResp, err := client.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	rangeBytes, _ := io.ReadAll(rangeResp.Body)
	rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || len(rangeBytes) != 101 {
		t.Fatalf("expected 206 with 101 bytes, got status=%d len=%d", rangeResp.StatusCode, len(rangeBytes))
	}

	// Verify subtitle listing and WebVTT serving
	subListResp, err := client.Get(ts.URL + "/api/media/" + movieID + "/subtitles")
	if err != nil {
		t.Fatal(err)
	}
	var subs struct {
		Subtitles []struct {
			URL string `json:"url"`
		} `json:"subtitles"`
	}
	_ = json.NewDecoder(subListResp.Body).Decode(&subs)
	subListResp.Body.Close()
	if len(subs.Subtitles) != 1 {
		t.Fatalf("expected 1 subtitle, got %d", len(subs.Subtitles))
	}
	vttResp, err := client.Get(ts.URL + subs.Subtitles[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	vttBytes, _ := io.ReadAll(vttResp.Body)
	vttResp.Body.Close()
	if !strings.HasPrefix(string(vttBytes), "WEBVTT") {
		t.Fatalf("expected WEBVTT subtitle, got %q", string(vttBytes))
	}

	// 6. Post progress 500/1000 -> appears in Continue Watching
	resp = postJSON("/api/progress", map[string]any{"media_id": movieID, "position": 500, "duration": 1000})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save progress 50%% failed: %d", resp.StatusCode)
	}

	progResp, err := client.Get(ts.URL + "/api/progress")
	if err != nil {
		t.Fatal(err)
	}
	var cw struct {
		ContinueWatching []struct {
			Media struct {
				ID string `json:"id"`
			} `json:"media"`
			Position float64 `json:"position"`
		} `json:"continue_watching"`
	}
	_ = json.NewDecoder(progResp.Body).Decode(&cw)
	progResp.Body.Close()
	if len(cw.ContinueWatching) != 1 || cw.ContinueWatching[0].Media.ID != movieID || cw.ContinueWatching[0].Position != 500 {
		t.Fatalf("expected movie in Continue Watching at 500s, got %+v", cw.ContinueWatching)
	}

	// 7. Post progress 950/1000 -> marked completed and removed from Continue Watching
	resp = postJSON("/api/progress", map[string]any{"media_id": movieID, "position": 950, "duration": 1000})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save progress 95%% failed: %d", resp.StatusCode)
	}

	progResp, err = client.Get(ts.URL + "/api/progress")
	if err != nil {
		t.Fatal(err)
	}
	cw.ContinueWatching = nil
	_ = json.NewDecoder(progResp.Body).Decode(&cw)
	progResp.Body.Close()
	if len(cw.ContinueWatching) != 0 {
		t.Fatalf("expected Continue Watching empty after completion, got %+v", cw.ContinueWatching)
	}

	// 8. Request next episode for S01E01 -> returns S01E02
	nextResp, err := client.Get(ts.URL + "/api/media/" + ep1ID + "/next-episode")
	if err != nil {
		t.Fatal(err)
	}
	var nextData struct {
		NextEpisode *media.MediaItem `json:"next_episode"`
	}
	_ = json.NewDecoder(nextResp.Body).Decode(&nextData)
	nextResp.Body.Close()
	if nextData.NextEpisode == nil || nextData.NextEpisode.ID != ep2ID {
		t.Fatalf("expected next episode %s, got %+v", ep2ID, nextData.NextEpisode)
	}
}
