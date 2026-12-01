package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/server"
)

func setupMediaTestServer(t *testing.T) (*server.Server, *http.Cookie, map[string]string) {
	t.Helper()
	tmp := t.TempDir()
	moviesDir := filepath.Join(tmp, "Movies")
	showsDir := filepath.Join(tmp, "Shows")
	videosDir := filepath.Join(tmp, "Videos")

	// Create sample movies
	incepDir := filepath.Join(moviesDir, "Inception (2010)")
	if err := os.MkdirAll(incepDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incepDir, "Inception (2010).mp4"), []byte("movie"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incepDir, "Inception (2010).en.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incepDir, "poster.jpg"), []byte("jpgdata"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create sample show with unsorted season/episode creation order
	s1Dir := filepath.Join(showsDir, "Test Show", "Season 01")
	s2Dir := filepath.Join(showsDir, "Test Show", "Season 02")
	if err := os.MkdirAll(s1Dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s2Dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s1Dir, "S01E02.mkv"), []byte("e2"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s1Dir, "S01E01.mkv"), []byte("e1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s2Dir, "S02E01.mkv"), []byte("s2e1"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create sample general video
	tripDir := filepath.Join(videosDir, "Travel")
	if err := os.MkdirAll(tripDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tripDir, "Inception Vlog.mp4"), []byte("vlog"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Server:   config.ServerConfig{Address: ":0"},
		Database: config.DatabaseConfig{Path: filepath.Join(tmp, "media.db")},
		Libraries: map[string]config.LibraryConfig{
			"movies": {Enabled: true, Name: "Movies", Type: "movies", Path: moviesDir},
			"shows":  {Enabled: true, Name: "TV Shows", Type: "shows", Path: showsDir},
			"videos": {Enabled: true, Name: "Videos", Type: "videos", Path: videosDir},
		},
		Media: config.MediaConfig{TokenSecret: "media-test-secret"},
	}

	db, err := database.Open(cfg.Database.Path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	authSvc := auth.NewService(db, cfg.Media.TokenSecret)
	srv := server.NewServer(cfg, db, authSvc)

	// Setup admin and get session cookie
	rec := doJSONRequest(t, srv, http.MethodPost, "/api/auth/setup", map[string]string{
		"username": "admin",
		"password": "password123",
	}, nil, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	cookie := findCookie(rec.Result().Cookies(), "eiga_session")
	if cookie == nil {
		t.Fatal("missing session cookie")
	}

	// Trigger scans via API
	for _, libID := range []string{"movies", "shows", "videos"} {
		rec = doJSONRequest(t, srv, http.MethodPost, "/api/libraries/"+libID+"/scan", nil, []*http.Cookie{cookie}, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("scan %s failed: %d %s", libID, rec.Code, rec.Body.String())
		}
	}

	ids := map[string]string{
		"movie":  media.GenerateMediaID("movies", "Inception (2010)/Inception (2010).mp4"),
		"series": media.GenerateMediaID("shows", "Test Show"),
		"folder": media.GenerateMediaID("videos", "Travel"),
		"video":  media.GenerateMediaID("videos", "Travel/Inception Vlog.mp4"),
	}
	return srv, cookie, ids
}

func TestMediaAPI_LibrariesAndListing(t *testing.T) {
	srv, cookie, ids := setupMediaTestServer(t)

	// 1. GET /api/libraries
	rec := doJSONRequest(t, srv, http.MethodGet, "/api/libraries", nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/libraries status=%d body=%s", rec.Code, rec.Body.String())
	}
	var libsResp struct {
		Libraries []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Type      string `json:"type"`
			ItemCount int    `json:"item_count"`
		} `json:"libraries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &libsResp); err != nil {
		t.Fatalf("decode libraries: %v", err)
	}
	if len(libsResp.Libraries) != 3 {
		t.Fatalf("expected 3 libraries, got %d", len(libsResp.Libraries))
	}
	counts := map[string]int{}
	for _, l := range libsResp.Libraries {
		counts[l.ID] = l.ItemCount
	}
	if counts["movies"] != 1 || counts["shows"] != 1 || counts["videos"] != 1 {
		t.Errorf("unexpected library counts: %+v", counts)
	}

	// 2. GET /api/media filtered by library_id and parent_id
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/media?library_id=videos", nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/media?library_id=videos status=%d", rec.Code)
	}
	var mediaListResp struct {
		Items []media.MediaItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mediaListResp); err != nil {
		t.Fatal(err)
	}
	if len(mediaListResp.Items) != 1 || mediaListResp.Items[0].ID != ids["folder"] {
		t.Fatalf("expected root folder in videos library, got %+v", mediaListResp.Items)
	}

	// Browse inside folder
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/media?library_id=videos&parent_id="+ids["folder"], nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/media with parent_id status=%d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mediaListResp); err != nil {
		t.Fatal(err)
	}
	if len(mediaListResp.Items) != 1 || mediaListResp.Items[0].ID != ids["video"] {
		t.Fatalf("expected vlog inside Travel folder, got %+v", mediaListResp.Items)
	}
}

func TestMediaAPI_DetailEpisodesSubtitlesSearchToken(t *testing.T) {
	srv, cookie, ids := setupMediaTestServer(t)

	// 3. GET /api/media/{id}
	rec := doJSONRequest(t, srv, http.MethodGet, "/api/media/"+ids["movie"], nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/media/{id} status=%d body=%s", rec.Code, rec.Body.String())
	}
	var detail struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Year        int    `json:"year"`
		ArtworkPath string `json:"artwork_path"`
		ArtworkURL  string `json:"artwork_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Title != "Inception" || detail.Year != 2010 || detail.ArtworkPath == "" || detail.ArtworkURL == "" {
		t.Errorf("unexpected movie detail: %+v", detail)
	}

	// Artwork endpoint serves image
	rec = doJSONRequest(t, srv, http.MethodGet, detail.ArtworkURL, nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK || rec.Body.String() != "jpgdata" {
		t.Errorf("GET artwork status=%d body=%q", rec.Code, rec.Body.String())
	}

	// 4. GET /api/media/{id}/episodes
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/media/"+ids["series"]+"/episodes", nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET episodes status=%d body=%s", rec.Code, rec.Body.String())
	}
	var epResp struct {
		Seasons []struct {
			SeasonNumber int               `json:"season_number"`
			Episodes     []media.MediaItem `json:"episodes"`
		} `json:"seasons"`
		Episodes []media.MediaItem `json:"episodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &epResp); err != nil {
		t.Fatal(err)
	}
	if len(epResp.Seasons) != 2 || len(epResp.Episodes) != 3 {
		t.Fatalf("expected 2 seasons and 3 episodes, got %d seasons, %d episodes", len(epResp.Seasons), len(epResp.Episodes))
	}
	if epResp.Seasons[0].SeasonNumber != 1 || epResp.Seasons[0].Episodes[0].EpisodeNumber != 1 || epResp.Seasons[0].Episodes[1].EpisodeNumber != 2 {
		t.Errorf("episodes not sorted numerically: %+v", epResp.Seasons)
	}

	// 5. GET /api/media/{id}/subtitles
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/media/"+ids["movie"]+"/subtitles", nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET subtitles status=%d body=%s", rec.Code, rec.Body.String())
	}
	var subResp struct {
		Subtitles []struct {
			ID       string `json:"id"`
			Language string `json:"language"`
			URL      string `json:"url"`
		} `json:"subtitles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &subResp); err != nil {
		t.Fatal(err)
	}
	if len(subResp.Subtitles) != 1 || subResp.Subtitles[0].Language != "en" || subResp.Subtitles[0].URL == "" {
		t.Errorf("unexpected subtitles response: %+v", subResp.Subtitles)
	}

	// 6. GET /api/search?q=Incep
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/search?q=Incep", nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET search status=%d body=%s", rec.Code, rec.Body.String())
	}
	var searchResp struct {
		Items []media.MediaItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &searchResp); err != nil {
		t.Fatal(err)
	}
	if len(searchResp.Items) != 2 {
		t.Errorf("expected 2 search matches for 'Incep' (movie + video), got %d: %+v", len(searchResp.Items), searchResp.Items)
	}

	// 7. GET /api/media/{id}/stream-token
	rec = doJSONRequest(t, srv, http.MethodGet, "/api/media/"+ids["movie"]+"/stream-token", nil, []*http.Cookie{cookie}, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET stream-token status=%d body=%s", rec.Code, rec.Body.String())
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tokResp); err != nil {
		t.Fatal(err)
	}
	if tokResp.Token == "" {
		t.Error("expected non-empty stream token")
	}
}
