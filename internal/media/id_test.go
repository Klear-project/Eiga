package media_test

import (
	"testing"

	"github.com/Klear-project/Eiga/internal/media"
)

func TestGenerateMediaID_Stability(t *testing.T) {
	id1 := media.GenerateMediaID("movies", "Sci-Fi/Inception (2010).mp4")
	id2 := media.GenerateMediaID("movies", "Sci-Fi/Inception (2010).mp4")

	if id1 == "" {
		t.Fatal("expected non-empty media ID")
	}
	if len(id1) != 16 {
		t.Errorf("expected 16-char hex ID, got len %d (%q)", len(id1), id1)
	}
	if id1 != id2 {
		t.Errorf("expected stable ID, got %q vs %q", id1, id2)
	}
}

func TestGenerateMediaID_PathNormalization(t *testing.T) {
	cases := []string{
		"Sci-Fi/Inception (2010).mp4",
		"./Sci-Fi/Inception (2010).mp4",
		`Sci-Fi\Inception (2010).mp4`,
		`.\Sci-Fi\Inception (2010).mp4`,
		"Sci-Fi//Inception (2010).mp4",
		"/Sci-Fi/Inception (2010).mp4",
	}

	expected := media.GenerateMediaID("movies", cases[0])
	for _, c := range cases[1:] {
		got := media.GenerateMediaID("movies", c)
		if got != expected {
			t.Errorf("GenerateMediaID(%q) = %q; want %q", c, got, expected)
		}
	}
}

func TestGenerateMediaID_Uniqueness(t *testing.T) {
	id1 := media.GenerateMediaID("movies", "Sci-Fi/Inception (2010).mp4")
	id2 := media.GenerateMediaID("movies", "Sci-Fi/Interstellar (2014).mp4")
	id3 := media.GenerateMediaID("other_movies", "Sci-Fi/Inception (2010).mp4")

	if id1 == id2 {
		t.Errorf("different relative paths collided: %q", id1)
	}
	if id1 == id3 {
		t.Errorf("different library IDs collided: %q", id1)
	}
}
