package streaming_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/streaming"
)

func TestRemux_LRUEviction(t *testing.T) {
	cacheDir := t.TempDir()

	// Create 3 files of 5 MiB each (total 15 MiB) with distinct access/mod times.
	now := time.Now()
	files := []struct {
		name string
		age  time.Duration
	}{
		{"oldest.mp4", 3 * time.Hour},
		{"middle.mp4", 2 * time.Hour},
		{"newest.mp4", 1 * time.Hour},
	}

	chunk := make([]byte, 5*1024*1024)
	for _, f := range files {
		p := filepath.Join(cacheDir, f.name)
		if err := os.WriteFile(p, chunk, 0644); err != nil {
			t.Fatal(err)
		}
		ts := now.Add(-f.age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}

	r := &streaming.Remuxer{
		CachePath:     cacheDir,
		MaxCacheBytes: 10 * 1024 * 1024, // 10 MiB limit
	}

	if err := r.PruneLRU(); err != nil {
		t.Fatalf("PruneLRU failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(cacheDir, "oldest.mp4")); !os.IsNotExist(err) {
		t.Errorf("expected oldest.mp4 to be evicted")
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "middle.mp4")); err != nil {
		t.Errorf("expected middle.mp4 to remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "newest.mp4")); err != nil {
		t.Errorf("expected newest.mp4 to remain: %v", err)
	}
}

func TestRemux_SafeCommandInvocation(t *testing.T) {
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "cache")

	// Mock ffmpeg script that logs arguments cleanly (verifying no shell interpolation)
	argsLog := filepath.Join(tmp, "ffmpeg_args.txt")
	mockFFmpeg := filepath.Join(tmp, "mock-ffmpeg.sh")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + argsLog + "\n" +
		"eval out=\\${$#}\n" +
		"echo 'remuxed' > \"$out\"\n"
	if err := os.WriteFile(mockFFmpeg, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	// Input filename containing shell metacharacters
	inputPath := filepath.Join(tmp, "movie; rm -rf $(touch pwned).mkv")
	if err := os.WriteFile(inputPath, []byte("mkv"), 0644); err != nil {
		t.Fatal(err)
	}

	r := &streaming.Remuxer{
		CachePath:     cacheDir,
		MaxCacheBytes: 100 * 1024 * 1024,
		FFmpegPath:    mockFFmpeg,
	}

	out, err := r.Remux(inputPath, "media123")
	if err != nil {
		t.Fatalf("Remux failed: %v", err)
	}
	if filepath.Base(out) != "media123.mp4" {
		t.Errorf("unexpected output path: %q", out)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("expected output file to exist: %v", err)
	}

	// Verify input path was passed intact as a single argument (not shell-expanded)
	rawArgs, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawArgs), inputPath) {
		t.Errorf("expected literal input path in ffmpeg args, got:\n%s", string(rawArgs))
	}
	if _, err := os.Stat("pwned"); !os.IsNotExist(err) {
		t.Fatal("command injection occurred!")
	}
}

func TestRemux_GracefulFallbackWhenMissingFFmpeg(t *testing.T) {
	tmp := t.TempDir()
	r := streaming.NewRemuxer(&config.MediaConfig{
		CachePath:  filepath.Join(tmp, "cache"),
		MaxCacheGB: 1,
	})
	r.FFmpegPath = ""
	r.FFprobePath = ""

	if _, err := r.Remux(filepath.Join(tmp, "video.mkv"), "id1"); err == nil {
		t.Error("expected error when ffmpeg is unavailable")
	}
	needs, err := r.NeedsRemux(filepath.Join(tmp, "video.mkv"))
	if err == nil || needs {
		t.Errorf("expected error and false when ffprobe is unavailable, got needs=%v err=%v", needs, err)
	}
}
