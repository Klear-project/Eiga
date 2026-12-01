package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Klear-project/Eiga/internal/config"
)

func TestConfig_DefaultConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	if cfg == nil {
		t.Fatal("expected non-nil default config")
	}

	if cfg.Server.Address != ":8081" {
		t.Errorf("expected Server.Address to be ':8081', got %q", cfg.Server.Address)
	}

	if cfg.Database.Path != "./data/eiga.db" {
		t.Errorf("expected Database.Path to be './data/eiga.db', got %q", cfg.Database.Path)
	}

	if cfg.Media.CachePath != "./data/cache" {
		t.Errorf("expected Media.CachePath to be './data/cache', got %q", cfg.Media.CachePath)
	}

	if cfg.Media.MaxCacheGB != 10 {
		t.Errorf("expected Media.MaxCacheGB to be 10, got %d", cfg.Media.MaxCacheGB)
	}

	if !cfg.Media.DownloadEnabled {
		t.Errorf("expected Media.DownloadEnabled to be true, got %v", cfg.Media.DownloadEnabled)
	}

	if cfg.Media.ScanIntervalSeconds != 300 {
		t.Errorf("expected Media.ScanIntervalSeconds to be 300, got %d", cfg.Media.ScanIntervalSeconds)
	}

	if !cfg.Plugins.Enabled {
		t.Errorf("expected Plugins.Enabled to be true, got %v", cfg.Plugins.Enabled)
	}

	if cfg.Plugins.Directory != "./plugins" {
		t.Errorf("expected Plugins.Directory to be './plugins', got %q", cfg.Plugins.Directory)
	}

	if !cfg.Casting.Enabled {
		t.Errorf("expected Casting.Enabled to be true, got %v", cfg.Casting.Enabled)
	}

	expectedLibraries := map[string]config.LibraryConfig{
		"movies": {
			Enabled: true,
			Name:    "Movies",
			Type:    "movies",
			Path:    "./Media/Movies",
		},
		"tv": {
			Enabled: true,
			Name:    "TV Shows",
			Type:    "shows",
			Path:    "./Media/TV Shows",
		},
		"anime": {
			Enabled: true,
			Name:    "Anime",
			Type:    "shows",
			Path:    "./Media/Anime",
		},
		"home": {
			Enabled: true,
			Name:    "Home Videos",
			Type:    "videos",
			Path:    "./Media/Home Videos",
		},
	}

	if len(cfg.Libraries) != len(expectedLibraries) {
		t.Fatalf("expected %d libraries, got %d", len(expectedLibraries), len(cfg.Libraries))
	}

	for k, exp := range expectedLibraries {
		actual, ok := cfg.Libraries[k]
		if !ok {
			t.Errorf("expected library %q to exist", k)
			continue
		}
		if actual != exp {
			t.Errorf("library %q mismatch: expected %+v, got %+v", k, exp, actual)
		}
	}
}

func TestConfig_SaveAndLoad(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "nested", "dir", "config.toml")

	// Verify saving default config creates nested directories and writes valid TOML
	if err := config.SaveDefault(configPath); err != nil {
		t.Fatalf("SaveDefault failed: %v", err)
	}

	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		t.Fatalf("expected config file to be created at %q", configPath)
	}

	loaded, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	expected := config.DefaultConfig()

	if loaded.Server != expected.Server {
		t.Errorf("Server mismatch: expected %+v, got %+v", expected.Server, loaded.Server)
	}
	if loaded.Database != expected.Database {
		t.Errorf("Database mismatch: expected %+v, got %+v", expected.Database, loaded.Database)
	}
	if loaded.Media != expected.Media {
		t.Errorf("Media mismatch: expected %+v, got %+v", expected.Media, loaded.Media)
	}
	if loaded.Casting != expected.Casting {
		t.Errorf("Casting mismatch: expected %+v, got %+v", expected.Casting, loaded.Casting)
	}
	if loaded.Plugins != expected.Plugins {
		t.Errorf("Plugins mismatch: expected %+v, got %+v", expected.Plugins, loaded.Plugins)
	}
	if !reflect.DeepEqual(loaded.Libraries, expected.Libraries) {
		t.Errorf("Libraries mismatch: expected %+v, got %+v", expected.Libraries, loaded.Libraries)
	}
}

func TestConfig_Load_Errors(t *testing.T) {
	tempDir := t.TempDir()

	// Non-existent file
	_, err := config.Load(filepath.Join(tempDir, "does-not-exist.toml"))
	if err == nil {
		t.Error("expected error loading non-existent file, got nil")
	}

	// Malformed TOML file
	badTomlPath := filepath.Join(tempDir, "bad.toml")
	if err := os.WriteFile(badTomlPath, []byte("invalid = [toml content"), 0644); err != nil {
		t.Fatalf("failed to write bad toml: %v", err)
	}
	_, err = config.Load(badTomlPath)
	if err == nil {
		t.Error("expected error loading malformed TOML, got nil")
	}
}

func TestConfig_ResolvePath(t *testing.T) {
	cfg := config.DefaultConfig()

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get cwd: %v", err)
	}

	// Relative path without leading dot
	relPath := filepath.Join("data", "eiga.db")
	expectedAbs := filepath.Join(cwd, relPath)
	if actual := cfg.ResolvePath(relPath); actual != expectedAbs {
		t.Errorf("ResolvePath(%q) = %q; expected %q", relPath, actual, expectedAbs)
	}

	// Relative path with leading dot
	dotRelPath := "./data/cache"
	expectedDotAbs := filepath.Join(cwd, "data", "cache")
	if actual := cfg.ResolvePath(dotRelPath); actual != expectedDotAbs {
		t.Errorf("ResolvePath(%q) = %q; expected %q", dotRelPath, actual, expectedDotAbs)
	}

	// Absolute path
	absPath := filepath.Join(os.TempDir(), "eiga-test-file.db")
	if actual := cfg.ResolvePath(absPath); actual != absPath {
		t.Errorf("ResolvePath(%q) = %q; expected %q", absPath, actual, absPath)
	}
}
