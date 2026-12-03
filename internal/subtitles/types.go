package subtitles

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Klear-project/Eiga/internal/config"
)

const (
	maxSubtitleBytes = 5 << 20 // 5 MiB
	httpTimeout      = 15 * time.Second
)

var ErrProviderNotConfigured = errors.New("subtitle provider is not configured")

// SearchQuery describes parameters for searching remote subtitle providers.
type SearchQuery struct {
	Query     string   `json:"query"`
	Language  string   `json:"language"`
	Season    int      `json:"season,omitempty"`
	Episode   int      `json:"episode,omitempty"`
	MovieHash string   `json:"movie_hash,omitempty"`
	Providers []string `json:"providers,omitempty"`
}

// SearchResult represents a single downloadable subtitle match from a provider.
type SearchResult struct {
	Provider        string `json:"provider"`
	ID              string `json:"id"`
	Title           string `json:"title"`
	Release         string `json:"release"`
	Language        string `json:"language"`
	Format          string `json:"format"`
	Downloads       int    `json:"downloads"`
	HearingImpaired bool   `json:"hearing_impaired"`
}

// DownloadedSubtitle holds the fetched subtitle payload and metadata.
type DownloadedSubtitle struct {
	Data     []byte
	Format   string
	Language string
	Filename string
}

// Provider defines the remote subtitle search and download contract.
type Provider interface {
	Name() string
	Configured() bool
	Search(ctx context.Context, q SearchQuery) ([]SearchResult, error)
	Download(ctx context.Context, id, language string) (DownloadedSubtitle, error)
}

// Manager coordinates remote subtitle providers configured for Eiga.
type Manager struct {
	mu            sync.RWMutex
	openSubtitles *OpenSubtitlesClient
	subSource     *SubSourceClient
}

// NewManager creates a subtitle Manager from SubtitlesConfig.
func NewManager(cfg config.SubtitlesConfig) *Manager {
	return &Manager{
		openSubtitles: NewOpenSubtitlesClient(cfg.OpenSubtitles),
		subSource:     NewSubSourceClient(cfg.SubSource),
	}
}

// NewManagerWithProviders builds a Manager with explicit clients (useful for testing).
func NewManagerWithProviders(osClient *OpenSubtitlesClient, ssClient *SubSourceClient) *Manager {
	return &Manager{
		openSubtitles: osClient,
		subSource:     ssClient,
	}
}

// EnabledProviders returns which remote providers currently have API keys configured.
func (m *Manager) EnabledProviders() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return map[string]bool{
		"opensubtitles": m.openSubtitles != nil && m.openSubtitles.Configured(),
		"subsource":     m.subSource != nil && m.subSource.Configured(),
	}
}

// Search queries all enabled (or specifically requested) subtitle providers and
// returns combined results alongside non-fatal provider warning strings.
func (m *Manager) Search(ctx context.Context, q SearchQuery) ([]SearchResult, []string) {
	m.mu.RLock()
	providers := make([]Provider, 0, 2)
	want := make(map[string]bool, len(q.Providers))
	for _, p := range q.Providers {
		p = strings.ToLower(strings.TrimSpace(p))
		if p != "" {
			want[p] = true
		}
	}
	if m.openSubtitles != nil && m.openSubtitles.Configured() && (len(want) == 0 || want["opensubtitles"]) {
		providers = append(providers, m.openSubtitles)
	}
	if m.subSource != nil && m.subSource.Configured() && (len(want) == 0 || want["subsource"]) {
		providers = append(providers, m.subSource)
	}
	m.mu.RUnlock()

	if len(providers) == 0 {
		return nil, []string{"no subtitle providers configured (set subtitles.opensubtitles.api_key or subtitles.subsource.api_key)"}
	}

	var results []SearchResult
	var warnings []string
	for _, p := range providers {
		res, err := p.Search(ctx, q)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", p.Name(), err))
			continue
		}
		results = append(results, res...)
	}
	return results, warnings
}

// Download fetches a subtitle file by provider name and provider-specific ID.
func (m *Manager) Download(ctx context.Context, providerName, id, language string) (DownloadedSubtitle, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	switch strings.ToLower(strings.TrimSpace(providerName)) {
	case "opensubtitles":
		if m.openSubtitles == nil || !m.openSubtitles.Configured() {
			return DownloadedSubtitle{}, ErrProviderNotConfigured
		}
		return m.openSubtitles.Download(ctx, id, language)
	case "subsource":
		if m.subSource == nil || !m.subSource.Configured() {
			return DownloadedSubtitle{}, ErrProviderNotConfigured
		}
		return m.subSource.Download(ctx, id, language)
	default:
		return DownloadedSubtitle{}, fmt.Errorf("unknown subtitle provider %q", providerName)
	}
}

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: httpTimeout}
}

func readLimitedBody(r io.Reader) ([]byte, error) {
	lr := io.LimitReader(r, maxSubtitleBytes+1)
	data, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if len(data) > maxSubtitleBytes {
		return nil, fmt.Errorf("subtitle payload exceeds %d bytes", maxSubtitleBytes)
	}
	return data, nil
}

// ExtractSubtitleFromZip safely extracts the first .srt or .vtt file from a ZIP archive.
func ExtractSubtitleFromZip(zipBytes []byte) ([]byte, string, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, "", "", fmt.Errorf("open zip: %w", err)
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := filepath.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			continue
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext != ".srt" && ext != ".vtt" {
			continue
		}
		if f.UncompressedSize64 > maxSubtitleBytes {
			return nil, "", "", fmt.Errorf("subtitle entry %q exceeds size limit", f.Name)
		}

		rc, err := f.Open()
		if err != nil {
			return nil, "", "", err
		}
		data, readErr := readLimitedBody(rc)
		_ = rc.Close()
		if readErr != nil {
			return nil, "", "", readErr
		}
		return data, strings.TrimPrefix(ext, "."), filepath.Base(clean), nil
	}

	return nil, "", "", errors.New("zip archive contained no .srt or .vtt subtitle file")
}

func normalizeLanguageCode(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	switch l {
	case "", "all":
		return ""
	case "english", "eng":
		return "en"
	case "japanese", "jpn", "jp":
		return "ja"
	case "spanish", "spa":
		return "es"
	case "french", "fre", "fra":
		return "fr"
	case "german", "ger", "deu":
		return "de"
	case "chinese", "chi", "zho":
		return "zh"
	case "korean", "kor":
		return "ko"
	case "portuguese", "por":
		return "pt"
	case "italian", "ita":
		return "it"
	case "russian", "rus":
		return "ru"
	case "arabic", "ara":
		return "ar"
	case "hindi", "hin":
		return "hi"
	default:
		return l
	}
}
