package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCLI_ZeroConfigStartupAndShutdown(t *testing.T) {
	tmp := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	cfgPath := filepath.Join(tmp, "config.toml")
	readyCh := make(chan string, 1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- run(ctx, runOptions{configPath: cfgPath, addrOverride: "127.0.0.1:0"}, readyCh)
	}()

	var baseURL string
	select {
	case baseURL = <-readyCh:
	case err := <-errCh:
		t.Fatalf("server exited prematurely: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server startup")
	}

	// Verify config.toml and ./plugins were auto-generated
	if _, err := os.Stat(cfgPath); err != nil {
		t.Errorf("expected default config.toml to be generated: %v", err)
	}
	if info, err := os.Stat(filepath.Join(tmp, "plugins")); err != nil || !info.IsDir() {
		t.Errorf("expected ./plugins directory to be created: %v", err)
	}

	// Verify /api/auth/status responds
	resp, err := http.Get(baseURL + "/api/auth/status")
	if err != nil {
		t.Fatalf("GET /api/auth/status failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
	var body struct {
		SetupRequired bool `json:"setup_required"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if !body.SetupRequired {
		t.Errorf("expected setup_required=true on fresh database")
	}

	// Cancel context -> graceful shutdown
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("unexpected error on shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}
