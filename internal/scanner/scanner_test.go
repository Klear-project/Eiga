package scanner_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/database"
	"github.com/Klear-project/Eiga/internal/media"
	"github.com/Klear-project/Eiga/internal/scanner"
)

func TestParseMovie(t *testing.T) {
	tests := []struct {
		filename   string
		foldername string
		wantTitle  string
		wantYear   int
	}{
		{"Interstellar (2014).mkv", "Interstellar (2014)", "Interstellar", 2014},
		{"Inception (2010).mp4", "", "Inception", 2010},
		{"Standalone Movie.mp4", "", "Standalone Movie", 0},
		{"movie.mp4", "Blade Runner 2049 (2017)", "movie", 2017},
		{"The.Matrix.1999.mp4", "", "The Matrix", 1999},
	}

	for _, tc := range tests {
		title, year := scanner.ParseMovie(tc.filename, tc.foldername)
		if title != tc.wantTitle || year != tc.wantYear {
			t.Errorf("ParseMovie(%q, %q) = (%q, %d); want (%q, %d)",
				tc.filename, tc.foldername, title, year, tc.wantTitle, tc.wantYear)
		}
	}
}

func TestParseEpisode(t *testing.T) {
	tests := []struct {
		filename    string
		wantSeason  int
		wantEpisode int
		wantTitle   string
	}{
		{"S01E02.mkv", 1, 2, ""},
		{"Breaking.Bad.1x03.mp4", 1, 3, ""},
		{"Season 02/05 - Ozymandias.mkv", 2, 5, "Ozymandias"},
		{"Show.S03E10.Finale.mp4", 3, 10, "Finale"},
	}

	for _, tc := range tests {
		season, ep, title := scanner.ParseEpisode(tc.filename)
		if season != tc.wantSeason || ep != tc.wantEpisode || title != tc.wantTitle {
			t.Errorf("ParseEpisode(%q) = (%d, %d, %q); want (%d, %d, %q)",
				tc.filename, season, ep, title, tc.wantSeason, tc.wantEpisode, tc.wantTitle)
		}
	}
}

func TestDiscoverArtwork(t *testing.T) {
	dir := t.TempDir()

	if got := scanner.DiscoverArtwork(dir); got != "" {
		t.Fatalf("expected empty artwork in empty dir, got %q", got)
	}

	// Backdrop PNG with mixed case
	backdropPath := filepath.Join(dir, "BackDrop.PNG")
	if err := os.WriteFile(backdropPath, []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := scanner.DiscoverArtwork(dir); got != backdropPath {
		t.Errorf("DiscoverArtwork = %q; want %q", got, backdropPath)
	}

	// Poster JPG takes precedence over backdrop
	posterPath := filepath.Join(dir, "Poster.JPG")
	if err := os.WriteFile(posterPath, []byte("jpg"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := scanner.DiscoverArtwork(dir); got != posterPath {
		t.Errorf("DiscoverArtwork = %q; want %q", got, posterPath)
	}
}

func TestDiscoverSubtitles(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "Movie.mp4")
	if err := os.WriteFile(videoPath, []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}

	files := []string{
		"Movie.en.srt",
		"Movie.srt",
		"Movie.vtt",
		"OtherMovie.en.srt", // must not match
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("sub"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	subs := scanner.DiscoverSubtitles(videoPath)
	if len(subs) != 3 {
		t.Fatalf("expected 3 subtitles, got %d: %+v", len(subs), subs)
	}

	seen := map[string]bool{}
	for _, sub := range subs {
		seen[sub.RelPath] = true
		if sub.ID == "" {
			t.Errorf("expected non-empty subtitle ID for %+v", sub)
		}
	}
	for _, want := range []string{"Movie.en.srt", "Movie.srt", "Movie.vtt"} {
		if !seen[want] {
			t.Errorf("missing expected subtitle %q", want)
		}
	}
}

func TestScanLibrary_Incremental(t *testing.T) {
	tmp := t.TempDir()
	db, err := database.Open(filepath.Join(tmp, "scan.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	moviesDir := filepath.Join(tmp, "Movies")
	movieSubDir := filepath.Join(moviesDir, "Interstellar (2014)")
	if err := os.MkdirAll(movieSubDir, 0755); err != nil {
		t.Fatal(err)
	}
	movie1 := filepath.Join(movieSubDir, "Interstellar (2014).mkv")
	movie2 := filepath.Join(moviesDir, "Standalone Movie.mp4")
	poster := filepath.Join(movieSubDir, "poster.jpg")

	if err := os.WriteFile(movie1, []byte("video1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(movie2, []byte("video2"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(poster, []byte("img"), 0644); err != nil {
		t.Fatal(err)
	}

	// Non-video file should be ignored
	if err := os.WriteFile(filepath.Join(moviesDir, "notes.txt"), []byte("ignore"), 0644); err != nil {
		t.Fatal(err)
	}

	libs := map[string]config.LibraryConfig{
		"movies": {
			Enabled: true,
			Name:    "Movies",
			Type:    "movies",
			Path:    moviesDir,
		},
	}

	sc := scanner.NewScanner(db, libs)
	if err := sc.ScanLibrary("movies"); err != nil {
		t.Fatalf("initial ScanLibrary failed: %v", err)
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id = 'movies'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected 2 movies, got %d", count)
	}

	// Record updated_at of movie1 to verify incremental rescan touches 0 rows.
	id1 := media.GenerateMediaID("movies", "Interstellar (2014)/Interstellar (2014).mkv")
	var updatedBefore string
	if err := db.QueryRow(`SELECT updated_at FROM media_items WHERE id = ?`, id1).Scan(&updatedBefore); err != nil {
		t.Fatalf("query movie1: %v", err)
	}

	if err := sc.ScanLibrary("movies"); err != nil {
		t.Fatalf("second ScanLibrary failed: %v", err)
	}

	var updatedAfter string
	if err := db.QueryRow(`SELECT updated_at FROM media_items WHERE id = ?`, id1).Scan(&updatedAfter); err != nil {
		t.Fatalf("query movie1 after rescan: %v", err)
	}
	if updatedBefore != updatedAfter {
		t.Errorf("incremental rescan modified unchanged item: before=%s after=%s", updatedBefore, updatedAfter)
	}

	// Delete movie2 and rescan -> pruned from SQLite
	if err := os.Remove(movie2); err != nil {
		t.Fatal(err)
	}
	if err := sc.ScanLibrary("movies"); err != nil {
		t.Fatalf("third ScanLibrary failed: %v", err)
	}

	if err := db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id = 'movies'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 movie after pruning, got %d", count)
	}
}

func TestScanLibrary_ShowsAndVideos(t *testing.T) {
	tmp := t.TempDir()
	db, err := database.Open(filepath.Join(tmp, "shows.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	showsDir := filepath.Join(tmp, "Shows")
	season1Dir := filepath.Join(showsDir, "Breaking Bad", "Season 01")
	if err := os.MkdirAll(season1Dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(showsDir, "Breaking Bad", "poster.jpg"), []byte("p"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(season1Dir, "S01E01.mkv"), []byte("ep1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(season1Dir, "S01E02.mkv"), []byte("ep2"), 0644); err != nil {
		t.Fatal(err)
	}

	videosDir := filepath.Join(tmp, "Videos")
	tripDir := filepath.Join(videosDir, "Travel", "Japan Trip")
	if err := os.MkdirAll(tripDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tripDir, "Day 01.mp4"), []byte("v1"), 0644); err != nil {
		t.Fatal(err)
	}

	libs := map[string]config.LibraryConfig{
		"tv": {
			Enabled: true,
			Name:    "TV Shows",
			Type:    "shows",
			Path:    showsDir,
		},
		"home": {
			Enabled: true,
			Name:    "Home Videos",
			Type:    "videos",
			Path:    videosDir,
		},
		"broken": {
			Enabled: true,
			Name:    "Missing",
			Type:    "movies",
			Path:    filepath.Join(tmp, "does-not-exist"),
		},
	}

	sc := scanner.NewScanner(db, libs)
	// ScanAll should not abort when one library is missing
	_ = sc.ScanAll()

	var seriesCount, seasonCount, episodeCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id='tv' AND type='series'`).Scan(&seriesCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id='tv' AND type='season'`).Scan(&seasonCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id='tv' AND type='episode'`).Scan(&episodeCount)

	if seriesCount != 1 || seasonCount != 1 || episodeCount != 2 {
		t.Errorf("unexpected show hierarchy counts: series=%d season=%d episode=%d", seriesCount, seasonCount, episodeCount)
	}

	var folderCount, videoCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id='home' AND type='folder'`).Scan(&folderCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_items WHERE library_id='home' AND type='video'`).Scan(&videoCount)
	if folderCount != 2 || videoCount != 1 {
		t.Errorf("unexpected general video counts: folders=%d videos=%d", folderCount, videoCount)
	}
}
