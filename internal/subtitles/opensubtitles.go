package subtitles

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Klear-project/Eiga/internal/config"
)

const defaultOpenSubtitlesBaseURL = "https://api.opensubtitles.com/api/v1"

// OpenSubtitlesClient implements the OpenSubtitles REST API v1 client.
type OpenSubtitlesClient struct {
	BaseURL    string
	APIKey     string
	UserAgent  string
	Username   string
	Password   string
	HTTPClient *http.Client

	mu      sync.Mutex
	token   string
	apiBase string
}

// NewOpenSubtitlesClient constructs an OpenSubtitlesClient from config.
func NewOpenSubtitlesClient(cfg config.OpenSubtitlesConfig) *OpenSubtitlesClient {
	ua := strings.TrimSpace(cfg.UserAgent)
	if ua == "" {
		ua = "Eiga v1.0"
	}
	return &OpenSubtitlesClient{
		BaseURL:    defaultOpenSubtitlesBaseURL,
		APIKey:     strings.TrimSpace(cfg.APIKey),
		UserAgent:  ua,
		Username:   strings.TrimSpace(cfg.Username),
		Password:   cfg.Password,
		HTTPClient: defaultHTTPClient(),
	}
}

func (c *OpenSubtitlesClient) Name() string     { return "opensubtitles" }
func (c *OpenSubtitlesClient) Configured() bool { return c.APIKey != "" }

func (c *OpenSubtitlesClient) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return defaultOpenSubtitlesBaseURL
}

func (c *OpenSubtitlesClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return defaultHTTPClient()
}

func (c *OpenSubtitlesClient) applyHeaders(req *http.Request) {
	req.Header.Set("Api-Key", c.APIKey)
	ua := c.UserAgent
	if ua == "" {
		ua = "Eiga v1.0"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")
}

type osSearchResponse struct {
	Data []struct {
		ID         string `json:"id"`
		Attributes struct {
			Language        string `json:"language"`
			DownloadCount   int    `json:"download_count"`
			HearingImpaired bool   `json:"hearing_impaired"`
			Release         string `json:"release"`
			FeatureDetails  struct {
				Title     string `json:"title"`
				MovieName string `json:"movie_name"`
			} `json:"feature_details"`
			Files []struct {
				FileID   int    `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"files"`
		} `json:"attributes"`
	} `json:"data"`
}

// Search queries OpenSubtitles GET /subtitles using Api-Key + User-Agent.
func (c *OpenSubtitlesClient) Search(ctx context.Context, q SearchQuery) ([]SearchResult, error) {
	if !c.Configured() {
		return nil, ErrProviderNotConfigured
	}

	params := url.Values{}
	if strings.TrimSpace(q.Query) != "" {
		params.Set("query", strings.TrimSpace(q.Query))
	}
	if lang := normalizeLanguageCode(q.Language); lang != "" {
		params.Set("languages", lang)
	}
	if q.Season > 0 {
		params.Set("season_number", strconv.Itoa(q.Season))
	}
	if q.Episode > 0 {
		params.Set("episode_number", strconv.Itoa(q.Episode))
	}
	if strings.TrimSpace(q.MovieHash) != "" {
		params.Set("moviehash", strings.TrimSpace(q.MovieHash))
	}

	endpoint := c.baseURL() + "/subtitles?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := readLimitedBody(resp.Body)
		return nil, fmt.Errorf("search failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload osSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode opensubtitles response: %w", err)
	}

	out := make([]SearchResult, 0, len(payload.Data))
	for _, item := range payload.Data {
		if len(item.Attributes.Files) == 0 {
			continue
		}
		f := item.Attributes.Files[0]
		title := item.Attributes.FeatureDetails.Title
		if title == "" {
			title = item.Attributes.FeatureDetails.MovieName
		}
		release := item.Attributes.Release
		if release == "" {
			release = f.FileName
		}
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(f.FileName)), ".")
		if ext != "srt" && ext != "vtt" {
			ext = "srt"
		}
		out = append(out, SearchResult{
			Provider:        "opensubtitles",
			ID:              strconv.Itoa(f.FileID),
			Title:           title,
			Release:         release,
			Language:        normalizeLanguageCode(item.Attributes.Language),
			Format:          ext,
			Downloads:       item.Attributes.DownloadCount,
			HearingImpaired: item.Attributes.HearingImpaired,
		})
	}
	return out, nil
}

type osLoginResponse struct {
	Token   string `json:"token"`
	BaseURL string `json:"base_url"`
}

func (c *OpenSubtitlesClient) ensureToken(ctx context.Context, forceRefresh bool) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !forceRefresh && c.token != "" {
		base := c.apiBase
		if base == "" {
			base = c.baseURL()
		}
		return c.token, base, nil
	}

	if c.Username == "" || c.Password == "" {
		return "", "", errors.New("opensubtitles username and password are required to download subtitles")
	}

	bodyBytes, err := json.Marshal(map[string]string{
		"username": c.Username,
		"password": c.Password,
	})
	if err != nil {
		return "", "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/login", bytes.NewReader(bodyBytes))
	if err != nil {
		return "", "", err
	}
	c.applyHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := readLimitedBody(resp.Body)
		return "", "", fmt.Errorf("login failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var loginResp osLoginResponse
	if err := json.NewDecoder(resp.Body).Decode(&loginResp); err != nil {
		return "", "", fmt.Errorf("decode login response: %w", err)
	}
	if loginResp.Token == "" {
		return "", "", errors.New("opensubtitles login returned empty token")
	}

	apiBase := c.baseURL()
	if c.BaseURL == "" || c.BaseURL == defaultOpenSubtitlesBaseURL {
		if b := strings.TrimSpace(loginResp.BaseURL); b != "" {
			if !strings.HasPrefix(b, "http://") && !strings.HasPrefix(b, "https://") {
				b = "https://" + b
			}
			apiBase = strings.TrimRight(b, "/") + "/api/v1"
		}
	}

	c.token = loginResp.Token
	c.apiBase = apiBase
	return c.token, apiBase, nil
}

type osDownloadResponse struct {
	Link     string `json:"link"`
	FileName string `json:"file_name"`
}

// Download logs in (if needed), requests a temporary download link via POST /download,
// and fetches the subtitle bytes.
func (c *OpenSubtitlesClient) Download(ctx context.Context, id, language string) (DownloadedSubtitle, error) {
	if !c.Configured() {
		return DownloadedSubtitle{}, ErrProviderNotConfigured
	}
	fileID, err := strconv.Atoi(strings.TrimSpace(id))
	if err != nil || fileID <= 0 {
		return DownloadedSubtitle{}, fmt.Errorf("invalid opensubtitles file_id %q", id)
	}

	dlResp, err := c.requestDownloadLink(ctx, fileID, false)
	if err != nil {
		return DownloadedSubtitle{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlResp.Link, nil)
	if err != nil {
		return DownloadedSubtitle{}, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return DownloadedSubtitle{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return DownloadedSubtitle{}, fmt.Errorf("download file failed (%d)", resp.StatusCode)
	}
	data, err := readLimitedBody(resp.Body)
	if err != nil {
		return DownloadedSubtitle{}, err
	}

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(dlResp.FileName)), ".")
	if ext != "srt" && ext != "vtt" {
		if strings.HasPrefix(strings.TrimSpace(string(data)), "WEBVTT") {
			ext = "vtt"
		} else {
			ext = "srt"
		}
	}
	return DownloadedSubtitle{
		Data:     data,
		Format:   ext,
		Language: normalizeLanguageCode(language),
		Filename: dlResp.FileName,
	}, nil
}

func (c *OpenSubtitlesClient) requestDownloadLink(ctx context.Context, fileID int, retry bool) (osDownloadResponse, error) {
	token, apiBase, err := c.ensureToken(ctx, retry)
	if err != nil {
		return osDownloadResponse{}, err
	}

	payload, _ := json.Marshal(map[string]int{"file_id": fileID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/download", bytes.NewReader(payload))
	if err != nil {
		return osDownloadResponse{}, err
	}
	c.applyHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return osDownloadResponse{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized && !retry {
		return c.requestDownloadLink(ctx, fileID, true)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := readLimitedBody(resp.Body)
		return osDownloadResponse{}, fmt.Errorf("download link failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var out osDownloadResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return osDownloadResponse{}, fmt.Errorf("decode download link: %w", err)
	}
	if out.Link == "" {
		return osDownloadResponse{}, errors.New("opensubtitles returned empty download link")
	}
	return out, nil
}

// OpenSubtitlesHash computes the standard 64-bit OpenSubtitles moviehash for path.
func OpenSubtitlesHash(path string) (string, error) {
	const chunkSize = 65536
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := fi.Size()
	if size < chunkSize {
		return "", errors.New("file too small for opensubtitles hash")
	}

	buf := make([]byte, chunkSize)
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", err
	}
	var hash uint64 = uint64(size)
	for i := 0; i < chunkSize; i += 8 {
		hash += binary.LittleEndian.Uint64(buf[i : i+8])
	}

	if _, err := f.Seek(size-chunkSize, io.SeekStart); err != nil {
		return "", err
	}
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", err
	}
	for i := 0; i < chunkSize; i += 8 {
		hash += binary.LittleEndian.Uint64(buf[i : i+8])
	}

	return fmt.Sprintf("%016x", hash), nil
}
