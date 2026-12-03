package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Config holds the full Eiga server configuration.
type Config struct {
	Server    ServerConfig    `toml:"server"`
	Database  DatabaseConfig  `toml:"database"`
	Media     MediaConfig     `toml:"media"`
	Subtitles SubtitlesConfig `toml:"subtitles"`
	Auth      AuthConfig      `toml:"auth"`
	Casting   CastingConfig   `toml:"casting"`
	Plugins   PluginsConfig   `toml:"plugins"`
}

// ServerConfig configures the HTTP listener and optional external URL.
type ServerConfig struct {
	Address   string `toml:"address"`
	PublicURL string `toml:"public_url"`
}

// DatabaseConfig configures SQLite storage.
type DatabaseConfig struct {
	Path string `toml:"path"`
}

// MediaConfig configures media library roots, cache limits, scanning, and downloads.
type MediaConfig struct {
	Root                string `toml:"root"`
	Movies              string `toml:"movies"`
	TV                  string `toml:"tv"`
	Anime               string `toml:"anime"`
	Videos              string `toml:"videos"`
	CachePath           string `toml:"cache_path"`
	MaxCacheGB          int    `toml:"max_cache_gb"`
	ScanIntervalSeconds int    `toml:"scan_interval_seconds"`
	DownloadEnabled     bool   `toml:"download_enabled"`
}

// AuthConfig configures user registration and ephemeral stream token signing.
type AuthConfig struct {
	AllowRegistration bool   `toml:"allow_registration"`
	TokenSecret       string `toml:"token_secret"`
}

// CastingConfig configures Google Cast support.
type CastingConfig struct {
	Enabled bool `toml:"enabled"`
}

// PluginsConfig configures external JSON-RPC and frontend plugins.
type PluginsConfig struct {
	Enabled   bool   `toml:"enabled"`
	Directory string `toml:"directory"`
}

// SubtitlesConfig configures remote subtitle providers and fallback cache storage.
type SubtitlesConfig struct {
	CachePath        string              `toml:"cache_path"`
	DefaultLanguages []string            `toml:"default_languages"`
	OpenSubtitles    OpenSubtitlesConfig `toml:"opensubtitles"`
	SubSource        SubSourceConfig     `toml:"subsource"`
}

// OpenSubtitlesConfig configures OpenSubtitles REST API v1 credentials.
type OpenSubtitlesConfig struct {
	APIKey    string `toml:"api_key"`
	UserAgent string `toml:"user_agent"`
	Username  string `toml:"username"`
	Password  string `toml:"password"`
}

// SubSourceConfig configures SubSource API v1 credentials.
type SubSourceConfig struct {
	APIKey string `toml:"api_key"`
}

// CategoryOverrides returns explicit per-category directory overrides keyed by category slug.
func (m MediaConfig) CategoryOverrides() map[string]string {
	return map[string]string{
		"movies": m.Movies,
		"tv":     m.TV,
		"anime":  m.Anime,
		"videos": m.Videos,
	}
}

// DefaultConfig returns a Config populated with recommended defaults.
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Address:   ":8082",
			PublicURL: "",
		},
		Database: DatabaseConfig{
			Path: "./data/eiga.db",
		},
		Media: MediaConfig{
			Root:                "./Media",
			CachePath:           "./data/remux-cache",
			MaxCacheGB:          10,
			ScanIntervalSeconds: 300,
			DownloadEnabled:     true,
		},
		Subtitles: SubtitlesConfig{
			CachePath:        "./data/subtitles",
			DefaultLanguages: []string{"en"},
			OpenSubtitles: OpenSubtitlesConfig{
				UserAgent: "Eiga v1.0",
			},
		},
		Auth: AuthConfig{
			AllowRegistration: false,
			TokenSecret:       "",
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

// Load reads and decodes a TOML configuration file on top of DefaultConfig.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	cfg := DefaultConfig()
	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config toml: %w", err)
	}
	cfg.ApplyEnv()

	return cfg, nil
}

// ApplyEnv overlays supported environment variable secrets and overrides onto cfg.
func (c *Config) ApplyEnv() {
	if v := strings.TrimSpace(os.Getenv("EIGA_OPENSUBTITLES_API_KEY")); v != "" {
		c.Subtitles.OpenSubtitles.APIKey = v
	}
	if v := strings.TrimSpace(os.Getenv("EIGA_OPENSUBTITLES_USER_AGENT")); v != "" {
		c.Subtitles.OpenSubtitles.UserAgent = v
	}
	if v := strings.TrimSpace(os.Getenv("EIGA_OPENSUBTITLES_USERNAME")); v != "" {
		c.Subtitles.OpenSubtitles.Username = v
	}
	if v := os.Getenv("EIGA_OPENSUBTITLES_PASSWORD"); v != "" {
		c.Subtitles.OpenSubtitles.Password = v
	}
	if v := strings.TrimSpace(os.Getenv("EIGA_SUBSOURCE_API_KEY")); v != "" {
		c.Subtitles.SubSource.APIKey = v
	}
}

// SaveDefault writes DefaultConfig as TOML to path, creating parent directories if needed.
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

// ResolvePath resolves relOrAbs to an absolute cleaned path.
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
