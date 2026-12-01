package streaming

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"eiga/internal/config"
)

const (
	ffprobeTimeout = 10 * time.Second
	ffmpegTimeout  = 5 * time.Minute
)

var (
	ErrFFmpegUnavailable  = errors.New("ffmpeg executable not found")
	ErrFFprobeUnavailable = errors.New("ffprobe executable not found")
)

// Remuxer performs on-demand container remuxing (without re-encoding) into an
// LRU-managed disk cache.
type Remuxer struct {
	CachePath     string
	MaxCacheBytes int64
	FFmpegPath    string
	FFprobePath   string

	mu sync.Mutex
}

// NewRemuxer creates a Remuxer configured from MediaConfig and environment overrides.
func NewRemuxer(cfg *config.MediaConfig) *Remuxer {
	cachePath := cfg.CachePath
	if cachePath != "" && !filepath.IsAbs(cachePath) {
		if abs, err := filepath.Abs(cachePath); err == nil {
			cachePath = abs
		}
	}

	maxBytes := int64(cfg.MaxCacheGB) * 1024 * 1024 * 1024
	if maxBytes < 0 {
		maxBytes = 0
	}

	return &Remuxer{
		CachePath:     cachePath,
		MaxCacheBytes: maxBytes,
		FFmpegPath:    findExecutable([]string{"EIGA_FFMPEG", "WEEBSTREAM_FFMPEG"}, "ffmpeg"),
		FFprobePath:   findExecutable([]string{"EIGA_FFPROBE", "WEEBSTREAM_FFPROBE"}, "ffprobe"),
	}
}

func findExecutable(envVars []string, defaultName string) string {
	for _, env := range envVars {
		if val := strings.TrimSpace(os.Getenv(env)); val != "" {
			if path, err := exec.LookPath(val); err == nil {
				return path
			}
		}
	}
	if path, err := exec.LookPath(defaultName); err == nil {
		return path
	}
	return ""
}

type ffprobeFormatOutput struct {
	Format struct {
		FormatName string `json:"format_name"`
	} `json:"format"`
}

// NeedsRemux inspects filePath via ffprobe and reports whether its container
// should be remuxed to MP4 for browser or Chromecast compatibility.
func (r *Remuxer) NeedsRemux(filePath string) (bool, error) {
	if r.FFprobePath == "" {
		return false, ErrFFprobeUnavailable
	}

	ctx, cancel := context.WithTimeout(context.Background(), ffprobeTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, r.FFprobePath,
		"-v", "error",
		"-show_entries", "format=format_name",
		"-of", "json",
		filePath,
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("ffprobe failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	var out ffprobeFormatOutput
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return false, fmt.Errorf("parse ffprobe output: %w", err)
	}

	formats := strings.Split(strings.ToLower(out.Format.FormatName), ",")
	for _, f := range formats {
		f = strings.TrimSpace(f)
		if f == "mp4" || f == "mov" || f == "webm" {
			return false, nil
		}
	}
	return out.Format.FormatName != "", nil
}

// Remux remuxes filePath into a faststart MP4 in CachePath without re-encoding
// and enforces LRU cache eviction.
func (r *Remuxer) Remux(filePath, mediaID string) (string, error) {
	if isInvalidID(mediaID) {
		return "", fmt.Errorf("invalid media id")
	}
	if r.FFmpegPath == "" {
		return "", ErrFFmpegUnavailable
	}
	if r.CachePath == "" {
		return "", fmt.Errorf("cache path is empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := os.MkdirAll(r.CachePath, 0755); err != nil {
		return "", fmt.Errorf("create cache dir: %w", err)
	}

	finalPath := filepath.Join(r.CachePath, mediaID+".mp4")
	if fi, err := os.Stat(finalPath); err == nil && !fi.IsDir() && fi.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(finalPath, now, now)
		return finalPath, nil
	}

	tmpPath := filepath.Join(r.CachePath, mediaID+".tmp.mp4")
	_ = os.Remove(tmpPath)

	ctx, cancel := context.WithTimeout(context.Background(), ffmpegTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, r.FFmpegPath,
		"-hide_banner",
		"-loglevel", "error",
		"-y",
		"-i", filePath,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-c", "copy",
		"-movflags", "+faststart",
		tmpPath,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("ffmpeg remux failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("rename remux output: %w", err)
	}

	_ = r.pruneLRULocked()
	return finalPath, nil
}

// PruneLRU removes the least-recently-accessed cached files until total cache
// size is at or below MaxCacheBytes.
func (r *Remuxer) PruneLRU() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pruneLRULocked()
}

type cachedFile struct {
	path       string
	size       int64
	accessTime time.Time
}

func (r *Remuxer) pruneLRULocked() error {
	if r.MaxCacheBytes <= 0 || r.CachePath == "" {
		return nil
	}

	entries, err := os.ReadDir(r.CachePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read cache directory: %w", err)
	}

	var files []cachedFile
	var totalBytes int64

	for _, entry := range entries {
		if entry.IsDir() || strings.Contains(entry.Name(), ".tmp.") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(r.CachePath, entry.Name())
		atime := fileAccessTime(info)
		files = append(files, cachedFile{
			path:       fullPath,
			size:       info.Size(),
			accessTime: atime,
		})
		totalBytes += info.Size()
	}

	if totalBytes <= r.MaxCacheBytes {
		return nil
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].accessTime.Before(files[j].accessTime)
	})

	for _, f := range files {
		if totalBytes <= r.MaxCacheBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			totalBytes -= f.size
		}
	}

	return nil
}

func fileAccessTime(fi os.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st != nil {
		atime := time.Unix(int64(st.Atim.Sec), int64(st.Atim.Nsec))
		if !atime.IsZero() {
			return atime
		}
	}
	return fi.ModTime()
}
