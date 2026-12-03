package integration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/server"
)

func readLinuxRSSBytes() (int64, error) {
	data, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0, fmt.Errorf("unexpected statm format: %q", string(data))
	}
	rssPages, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0, err
	}
	return rssPages * int64(os.Getpagesize()), nil
}

func TestMemory_BaselineIdleFootprint(t *testing.T) {
	tmp := t.TempDir()
	moviesDir := filepath.Join(tmp, "Media", "Movies")
	if err := os.MkdirAll(moviesDir, 0755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := os.WriteFile(filepath.Join(moviesDir, fmt.Sprintf("Movie %02d (2020).mp4", i)), []byte("stub"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := config.DefaultConfig()
	cfg.Database.Path = filepath.Join(tmp, "mem.db")
	cfg.Media.Root = filepath.Join(tmp, "Media")
	cfg.Auth.TokenSecret = "mem-secret"
	cfg.Plugins.Enabled = false

	store, err := auth.OpenWithSecret(cfg.Database.Path, cfg.Auth.TokenSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	libMgr, err := library.NewManager(cfg.Media.Root, nil)
	if err != nil {
		t.Fatal(err)
	}

	_ = server.NewServer(cfg, store, libMgr)

	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	allocMB := float64(ms.Alloc) / (1024 * 1024)
	t.Logf("Go HeapAlloc after GC: %.2f MB", allocMB)

	rssBytes, err := readLinuxRSSBytes()
	if err != nil {
		t.Skipf("unable to read /proc/self/statm: %v", err)
	}
	rssMB := float64(rssBytes) / (1024 * 1024)
	t.Logf("Process RSS (/proc/self/statm): %.2f MB", rssMB)

	if allocMB > 15.0 {
		t.Errorf("expected Go HeapAlloc under 15 MB, got %.2f MB", allocMB)
	}
}
