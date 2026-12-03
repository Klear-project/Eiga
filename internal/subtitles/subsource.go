package subtitles

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Klear-project/Eiga/internal/config"
)

const defaultSubSourceBaseURL = "https://api.subsource.net/api/v1"

// SubSourceClient implements the SubSource API v1 client.
type SubSourceClient struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
}

// NewSubSourceClient constructs a SubSourceClient from config.
func NewSubSourceClient(cfg config.SubSourceConfig) *SubSourceClient {
	return &SubSourceClient{
		BaseURL:    defaultSubSourceBaseURL,
		APIKey:     strings.TrimSpace(cfg.APIKey),
		HTTPClient: defaultHTTPClient(),
	}
}

func (c *SubSourceClient) Name() string     { return "subsource" }
func (c *SubSourceClient) Configured() bool { return c.APIKey != "" }

func (c *SubSourceClient) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return defaultSubSourceBaseURL
}

func (c *SubSourceClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient()
}

func (c *SubSourceClient) applyHeaders(req *http.Request) {
	req.Header.Set("X-API-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
}

type ssMovie struct {
	MovieID int    `json:"movieId"`
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Name    string `json:"movieName"`
}

func (m ssMovie) resolvedID() int {
	if m.MovieID > 0 {
		return m.MovieID
	}
	return m.ID
}

func (m ssMovie) resolvedTitle() string {
	if m.Title != "" {
		return m.Title
	}
	return m.Name
}

type ssSubtitle struct {
	SubtitleID      int    `json:"subtitleId"`
	ID              int    `json:"id"`
	Language        string `json:"language"`
	ReleaseName     string `json:"releaseName"`
	Release         string `json:"release"`
	DownloadCount   int    `json:"downloadCount"`
	Downloads       int    `json:"downloads"`
	HearingImpaired bool   `json:"hearingImpaired"`
}

func (s ssSubtitle) resolvedID() int {
	if s.SubtitleID > 0 {
		return s.SubtitleID
	}
	return s.ID
}

func (s ssSubtitle) resolvedRelease() string {
	if s.ReleaseName != "" {
		return s.ReleaseName
	}
	return s.Release
}

func (s ssSubtitle) resolvedDownloads() int {
	if s.DownloadCount > 0 {
		return s.DownloadCount
	}
	return s.Downloads
}

// Search searches SubSource movies/shows via GET /movies/search and retrieves subtitles via GET /subtitles.
func (c *SubSourceClient) Search(ctx context.Context, q SearchQuery) ([]SearchResult, error) {
	if !c.Configured() {
		return nil, ErrProviderNotConfigured
	}
	query := strings.TrimSpace(q.Query)
	if query == "" {
		return nil, nil
	}

	movies, err := c.searchMovies(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(movies) > 3 {
		movies = movies[:3]
	}

	wantLang := normalizeLanguageCode(q.Language)
	langParam := subSourceLanguageName(wantLang)

	var out []SearchResult
	for _, m := range movies {
		mid := m.resolvedID()
		if mid <= 0 {
			continue
		}
		subs, err := c.fetchMovieSubtitles(ctx, mid, langParam)
		if err != nil {
			continue
		}
		for _, sub := range subs {
			sid := sub.resolvedID()
			if sid <= 0 {
				continue
			}
			normLang := normalizeLanguageCode(sub.Language)
			if wantLang != "" && normLang != "" && normLang != wantLang {
				continue
			}
			out = append(out, SearchResult{
				Provider:        "subsource",
				ID:              strconv.Itoa(sid),
				Title:           m.resolvedTitle(),
				Release:         sub.resolvedRelease(),
				Language:        normLang,
				Format:          "srt",
				Downloads:       sub.resolvedDownloads(),
				HearingImpaired: sub.HearingImpaired,
			})
		}
	}
	return out, nil
}

func (c *SubSourceClient) searchMovies(ctx context.Context, query string) ([]ssMovie, error) {
	params := url.Values{}
	params.Set("searchType", "text")
	params.Set("q", query)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/movies/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("movie search failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var wrapped struct {
		Data []ssMovie `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Data != nil {
		return wrapped.Data, nil
	}
	var direct []ssMovie
	if err := json.Unmarshal(body, &direct); err != nil {
		return nil, fmt.Errorf("decode subsource movies: %w", err)
	}
	return direct, nil
}

func (c *SubSourceClient) fetchMovieSubtitles(ctx context.Context, movieID int, language string) ([]ssSubtitle, error) {
	params := url.Values{}
	params.Set("movieId", strconv.Itoa(movieID))
	params.Set("sort", "rating")
	params.Set("limit", "25")
	if language != "" {
		params.Set("language", language)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/subtitles?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("subtitles search failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var wrapped struct {
		Data []ssSubtitle `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Data != nil {
		return wrapped.Data, nil
	}
	var direct []ssSubtitle
	if err := json.Unmarshal(body, &direct); err != nil {
		return nil, fmt.Errorf("decode subsource subtitles: %w", err)
	}
	return direct, nil
}

// Download fetches GET /subtitles/{id}/download and extracts the .srt or .vtt payload.
func (c *SubSourceClient) Download(ctx context.Context, id, language string) (DownloadedSubtitle, error) {
	if !c.Configured() {
		return DownloadedSubtitle{}, ErrProviderNotConfigured
	}
	subID := strings.TrimSpace(id)
	if subID == "" {
		return DownloadedSubtitle{}, fmt.Errorf("invalid subsource subtitle id %q", id)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/subtitles/"+url.PathEscape(subID)+"/download", nil)
	if err != nil {
		return DownloadedSubtitle{}, err
	}
	req.Header.Set("X-API-Key", c.APIKey)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return DownloadedSubtitle{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := readLimitedBody(resp.Body)
		return DownloadedSubtitle{}, fmt.Errorf("download failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	raw, err := readLimitedBody(resp.Body)
	if err != nil {
		return DownloadedSubtitle{}, err
	}

	// SubSource returns a ZIP archive containing the subtitle file.
	if len(raw) >= 2 && bytes.Equal(raw[:2], []byte("PK")) {
		data, format, name, err := ExtractSubtitleFromZip(raw)
		if err != nil {
			return DownloadedSubtitle{}, err
		}
		return DownloadedSubtitle{
			Data:     data,
			Format:   format,
			Language: normalizeLanguageCode(language),
			Filename: name,
		}, nil
	}

	format := "srt"
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "WEBVTT") {
		format = "vtt"
	}
	return DownloadedSubtitle{
		Data:     raw,
		Format:   format,
		Language: normalizeLanguageCode(language),
		Filename: subID + "." + format,
	}, nil
}

var isoToSubSourceLang = map[string]string{
	"en": "english",
	"ja": "japanese",
	"es": "spanish",
	"fr": "french",
	"de": "german",
	"zh": "chinese",
	"ko": "korean",
	"pt": "portuguese",
	"it": "italian",
	"ru": "russian",
	"ar": "arabic",
	"hi": "hindi",
}

func subSourceLanguageName(code string) string {
	if name, ok := isoToSubSourceLang[normalizeLanguageCode(code)]; ok {
		return name
	}
	return strings.ToLower(strings.TrimSpace(code))
}
