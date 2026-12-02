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
