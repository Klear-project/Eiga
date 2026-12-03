package library

import (
	"os"
	"path/filepath"
	"testing"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestScanAllCategories(t *testing.T) {
	root := t.TempDir()

	// Movies: folder + loose file with matching poster
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "poster.jpg"))
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "backdrop.png"))
	touch(t, filepath.Join(root, "Movies", "Inception (2010)", "Inception.mp4"))
	touch(t, filepath.Join(root, "Movies", "Arrival.mkv"))
	touch(t, filepath.Join(root, "Movies", "Arrival.jpg"))

	// TV Shows: S01E10 vs S01E02 ordering + short S01 folder
	touch(t, filepath.Join(root, "TV Shows", "Dark", "poster.png"))
	touch(t, filepath.Join(root, "TV Shows", "Dark", "S01", "Dark.S01E10.mkv"))
	touch(t, filepath.Join(root, "TV Shows", "Dark", "S01", "Dark.S01E02.mkv"))

	// Anime: Season + Specials
	touch(t, filepath.Join(root, "Anime", "Bleach", "poster.jpg"))
	touch(t, filepath.Join(root, "Anime", "Bleach", "Season 01", "Episode 10.mp4"))
	touch(t, filepath.Join(root, "Anime", "Bleach", "Season 01", "Episode 2.mp4"))
	touch(t, filepath.Join(root, "Anime", "Bleach", "Specials", "Teaser.webm"))

	// Videos: nested folder + loose clip
	touch(t, filepath.Join(root, "Videos", "Travel", "Kyoto", "Day 1.mp4"))
	touch(t, filepath.Join(root, "Videos", "Clip.mov"))

	roots, err := ResolveRoots(root, nil)
	if err != nil {
		t.Fatalf("ResolveRoots: %v", err)
	}
	lib, err := Scan(roots)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	if len(lib.Movies) != 2 {
		t.Fatalf("expected 2 movies, got %d", len(lib.Movies))
	}
	if lib.Movies[0].Title != "Arrival" || lib.Movies[0].Poster != "movies/Arrival.jpg" {
		t.Fatalf("unexpected first movie: %+v", lib.Movies[0])
	}
	if lib.Movies[1].Title != "Inception (2010)" || lib.Movies[1].Backdrop != "movies/Inception (2010)/backdrop.png" {
		t.Fatalf("unexpected second movie: %+v", lib.Movies[1])
	}

	if len(lib.TV) != 1 || len(lib.TV[0].Seasons) != 1 {
		t.Fatalf("unexpected TV scan: %+v", lib.TV)
	}
	tvEps := lib.TV[0].Seasons[0].Episodes
	if len(tvEps) != 2 || tvEps[0].Number != 2 || tvEps[1].Number != 10 {
		t.Fatalf("expected S01E02 then S01E10, got %+v", tvEps)
	}

	if len(lib.Anime) != 1 || len(lib.Anime[0].Seasons) != 1 || len(lib.Anime[0].Specials) != 1 {
		t.Fatalf("unexpected Anime scan: %+v", lib.Anime)
	}
	animeEps := lib.Anime[0].Seasons[0].Episodes
	if len(animeEps) != 2 || animeEps[0].Number != 2 || animeEps[1].Number != 10 {
		t.Fatalf("expected Episode 2 then Episode 10, got %+v", animeEps)
	}

	if len(lib.Videos) != 2 {
		t.Fatalf("expected 2 video entries, got %d", len(lib.Videos))
	}
}

func TestScanSubtitlesAndMissingRoots(t *testing.T) {
	// Missing media root starts cleanly with empty library instead of erroring.
	mgr, err := NewManager(filepath.Join(t.TempDir(), "does-not-exist"), nil)
	if err != nil {
		t.Fatalf("NewManager with missing root failed: %v", err)
	}
	if len(mgr.Get().AllItems()) != 0 {
		t.Fatalf("expected empty library for missing root")
	}

	root := t.TempDir()
	touch(t, filepath.Join(root, "Movies", "Inception", "Inception.mp4"))
	touch(t, filepath.Join(root, "Movies", "Inception", "Inception.en.srt"))
	touch(t, filepath.Join(root, "Movies", "Inception", "Inception.vtt"))

	mgr, err = NewManager(root, nil)
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}
	lib := mgr.Get()
	if len(lib.Movies) != 1 || len(lib.Movies[0].Videos) != 1 {
		t.Fatalf("unexpected movies: %+v", lib.Movies)
	}
	subs := lib.Movies[0].Videos[0].Subtitles
	if len(subs) != 2 {
		t.Fatalf("expected 2 subtitles, got %d (%+v)", len(subs), subs)
	}
	if subs[0].Language != "en" || subs[0].Label != "English" || subs[0].Format != "srt" {
		t.Fatalf("unexpected first subtitle: %+v", subs[0])
	}
	if subs[1].Language != "und" || subs[1].Format != "vtt" {
		t.Fatalf("unexpected second subtitle: %+v", subs[1])
	}

	// Add a second movie and verify Rescan picks it up.
	touch(t, filepath.Join(root, "Movies", "Arrival.mkv"))
	lib, err = mgr.Rescan()
	if err != nil {
		t.Fatalf("Rescan failed: %v", err)
	}
	if len(lib.Movies) != 2 {
		t.Fatalf("expected 2 movies after Rescan, got %d", len(lib.Movies))
	}
}

func TestSaveSubtitle_SidecarAndCacheFallback(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "Media")
	cacheDir := filepath.Join(tmp, "sub-cache")
	videoPath := filepath.Join(root, "Movies", "Matrix.mp4")
	touch(t, videoPath)

	mgr, err := NewManagerWithCache(root, nil, cacheDir)
	if err != nil {
		t.Fatalf("NewManagerWithCache: %v", err)
	}

	// 1. Writable media dir saves sidecar next to video.
	sub, usedCache, err := SaveSubtitle(videoPath, "movies/Matrix.mp4", cacheDir, "en", "srt", []byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"))
	if err != nil {
		t.Fatalf("SaveSubtitle sidecar: %v", err)
	}
	if usedCache || sub.Path != "movies/Matrix.en.srt" {
		t.Fatalf("expected sidecar movies/Matrix.en.srt, got usedCache=%v sub=%+v", usedCache, sub)
	}
	if _, err := os.Stat(filepath.Join(root, "Movies", "Matrix.en.srt")); err != nil {
		t.Fatalf("expected sidecar file on disk: %v", err)
	}

	// 2. Unwritable video dir falls back to subCacheDir and is picked up by Rescan.
	holderFile := filepath.Join(tmp, "not-a-dir")
	touch(t, holderFile)
	fakeUnwritableVideo := filepath.Join(holderFile, "Matrix.mp4") // parent is a regular file, cannot create temp file there
	sub2, usedCache2, err := SaveSubtitle(fakeUnwritableVideo, "movies/Matrix.mp4", cacheDir, "ja", "vtt", []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nKonnichiwa\n"))
	if err != nil {
		t.Fatalf("SaveSubtitle cache fallback: %v", err)
	}
	if !usedCache2 || filepath.Dir(sub2.Path) != "subcache/"+MediaHash("movies/Matrix.mp4") {
		t.Fatalf("expected subcache fallback, got usedCache=%v sub=%+v", usedCache2, sub2)
	}

	lib, err := mgr.Rescan()
	if err != nil {
		t.Fatalf("Rescan: %v", err)
	}
	if len(lib.Movies) != 1 || len(lib.Movies[0].Videos[0].Subtitles) != 2 {
		t.Fatalf("expected both sidecar and cached subtitles after Rescan, got %+v", lib.Movies)
	}
}
