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

	if cfg.Server.Address != ":8082" {
		t.Errorf("expected Server.Address to be ':8082', got %q", cfg.Server.Address)
	}
	if cfg.Database.Path != "./data/eiga.db" {
		t.Errorf("expected Database.Path to be './data/eiga.db', got %q", cfg.Database.Path)
	}
	if cfg.Media.Root != "./Media" {
		t.Errorf("expected Media.Root to be './Media', got %q", cfg.Media.Root)
	}
	if cfg.Media.CachePath != "./data/remux-cache" {
		t.Errorf("expected Media.CachePath to be './data/remux-cache', got %q", cfg.Media.CachePath)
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
	if cfg.Auth.AllowRegistration {
		t.Errorf("expected Auth.AllowRegistration to be false, got %v", cfg.Auth.AllowRegistration)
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
	if cfg.Subtitles.CachePath != "./data/subtitles" {
		t.Errorf("expected Subtitles.CachePath './data/subtitles', got %q", cfg.Subtitles.CachePath)
	}
	if cfg.Subtitles.OpenSubtitles.UserAgent != "Eiga v1.0" {
		t.Errorf("expected OpenSubtitles UserAgent 'Eiga v1.0', got %q", cfg.Subtitles.OpenSubtitles.UserAgent)
	}
}

func TestConfig_SaveAndLoad(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "nested", "dir", "config.toml")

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
	if loaded.Auth != expected.Auth {
		t.Errorf("Auth mismatch: expected %+v, got %+v", expected.Auth, loaded.Auth)
	}
	if loaded.Casting != expected.Casting {
		t.Errorf("Casting mismatch: expected %+v, got %+v", expected.Casting, loaded.Casting)
	}
	if loaded.Plugins != expected.Plugins {
		t.Errorf("Plugins mismatch: expected %+v, got %+v", expected.Plugins, loaded.Plugins)
	}
	if !reflect.DeepEqual(loaded.Subtitles, expected.Subtitles) {
		t.Errorf("Subtitles mismatch: expected %+v, got %+v", expected.Subtitles, loaded.Subtitles)
	}
}

func TestConfig_ApplyEnv(t *testing.T) {
	t.Setenv("EIGA_OPENSUBTITLES_API_KEY", "os-key-123")
	t.Setenv("EIGA_OPENSUBTITLES_USERNAME", "os-user")
	t.Setenv("EIGA_OPENSUBTITLES_PASSWORD", "os-pass")
	t.Setenv("EIGA_OPENSUBTITLES_USER_AGENT", "CustomApp v2.0")
	t.Setenv("EIGA_SUBSOURCE_API_KEY", "ss-key-456")

	cfg := config.DefaultConfig()
	cfg.ApplyEnv()

	if cfg.Subtitles.OpenSubtitles.APIKey != "os-key-123" ||
		cfg.Subtitles.OpenSubtitles.Username != "os-user" ||
		cfg.Subtitles.OpenSubtitles.Password != "os-pass" ||
		cfg.Subtitles.OpenSubtitles.UserAgent != "CustomApp v2.0" ||
		cfg.Subtitles.SubSource.APIKey != "ss-key-456" {
		t.Fatalf("ApplyEnv did not populate subtitle credentials: %+v", cfg.Subtitles)
	}
}

func TestConfig_Load_Errors(t *testing.T) {
	tempDir := t.TempDir()

	if _, err := config.Load(filepath.Join(tempDir, "does-not-exist.toml")); err == nil {
		t.Error("expected error loading non-existent file, got nil")
	}

	badTomlPath := filepath.Join(tempDir, "bad.toml")
	if err := os.WriteFile(badTomlPath, []byte("invalid = [toml content"), 0644); err != nil {
		t.Fatalf("failed to write bad toml: %v", err)
	}
	if _, err := config.Load(badTomlPath); err == nil {
		t.Error("expected error loading malformed TOML, got nil")
	}
}

func TestConfig_ResolvePath(t *testing.T) {
	cfg := config.DefaultConfig()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get cwd: %v", err)
	}

	relPath := filepath.Join("data", "eiga.db")
	expectedAbs := filepath.Join(cwd, relPath)
	if actual := cfg.ResolvePath(relPath); actual != expectedAbs {
		t.Errorf("ResolvePath(%q) = %q; expected %q", relPath, actual, expectedAbs)
	}

	dotRelPath := "./data/remux-cache"
	expectedDotAbs := filepath.Join(cwd, "data", "remux-cache")
	if actual := cfg.ResolvePath(dotRelPath); actual != expectedDotAbs {
		t.Errorf("ResolvePath(%q) = %q; expected %q", dotRelPath, actual, expectedDotAbs)
	}

	absPath := filepath.Join(os.TempDir(), "eiga-test-file.db")
	if actual := cfg.ResolvePath(absPath); actual != absPath {
		t.Errorf("ResolvePath(%q) = %q; expected %q", absPath, actual, absPath)
	}
}
