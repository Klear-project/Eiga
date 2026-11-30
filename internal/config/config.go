package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Server    ServerConfig             `toml:"server"`
	Database  DatabaseConfig           `toml:"database"`
	Libraries map[string]LibraryConfig `toml:"libraries"`
	Media     MediaConfig              `toml:"media"`
	Casting   CastingConfig            `toml:"casting"`
	Plugins   PluginsConfig            `toml:"plugins"`
}

type ServerConfig struct {
	Address   string `toml:"address"`
	PublicURL string `toml:"public_url"`
}

type DatabaseConfig struct {
	Path string `toml:"path"`
}

type LibraryConfig struct {
	Enabled bool   `toml:"enabled"`
	Name    string `toml:"name"`
	Type    string `toml:"type"` // "movies", "shows", "videos"
	Path    string `toml:"path"`
}

type PluginsConfig struct {
	Enabled   bool   `toml:"enabled"`
	Directory string `toml:"directory"`
}

type MediaConfig struct {
	CachePath           string `toml:"cache_path"`
	MaxCacheGB          int    `toml:"max_cache_gb"`
	DownloadEnabled     bool   `toml:"download_enabled"`
	ScanIntervalSeconds int    `toml:"scan_interval_seconds"`
	TokenSecret         string `toml:"token_secret"`
}

type CastingConfig struct {
	Enabled bool `toml:"enabled"`
}

func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Address:   ":8081",
			PublicURL: "",
		},
		Database: DatabaseConfig{
			Path: "./data/eiga.db",
		},
		Libraries: map[string]LibraryConfig{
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
		},
		Media: MediaConfig{
			CachePath:           "./data/cache",
			MaxCacheGB:          10,
			DownloadEnabled:     true,
			ScanIntervalSeconds: 300,
			TokenSecret:         "",
		},
		Casting: CastingConfig{
			Enabled: true,
		},
		Plugins: PluginsConfig{
			Enabled:   true,
			Directory: "./plugins",
		},
	}
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	cfg := DefaultConfig()
	cfg.Libraries = make(map[string]LibraryConfig)
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config toml: %w", err)
	}

	return cfg, nil
}

func SaveDefault(path string) error {
	cfg := DefaultConfig()
	data, err := toml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal default config: %w", err)
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("create config directory: %w", err)
		}
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write default config: %w", err)
	}

	return nil
}

func (c *Config) ResolvePath(relOrAbs string) string {
	if filepath.IsAbs(relOrAbs) {
		return filepath.Clean(relOrAbs)
	}
	abs, err := filepath.Abs(relOrAbs)
	if err != nil {
		return filepath.Clean(relOrAbs)
	}
	return abs
}
