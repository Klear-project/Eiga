package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var validPluginIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// Manifest describes a plugin loaded from manifest.json.
type Manifest struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Description string       `json:"description"`
	Entry       string       `json:"entry"` // executable path relative to plugin dir
	Hooks       []string     `json:"hooks"` // e.g. "media.scanned", "playback.finish"
	Client      ClientConfig `json:"client"`
}

// ClientConfig declares optional frontend script and stylesheet assets.
type ClientConfig struct {
	Script string `json:"script"` // e.g. "client.js"
	Style  string `json:"style"`  // e.g. "theme.css"
}

// Plugin pairs a validated manifest with its on-disk directory.
type Plugin struct {
	Manifest Manifest
	Dir      string
}

func loadManifest(pluginDir string) (Manifest, error) {
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest.json: %w", err)
	}

	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest.json: %w", err)
	}

	if err := validateManifest(&m, pluginDir); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func validateManifest(m *Manifest, pluginDir string) error {
	if !validPluginIDRe.MatchString(m.ID) {
		return fmt.Errorf("invalid plugin id %q", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("plugin %q missing name", m.ID)
	}

	if m.Entry != "" {
		entryPath, err := ResolvePluginPath(pluginDir, m.Entry)
		if err != nil {
			return fmt.Errorf("plugin %q invalid entry: %w", m.ID, err)
		}
		fi, err := os.Stat(entryPath)
		if err != nil || fi.IsDir() {
			return fmt.Errorf("plugin %q entry %q not found", m.ID, m.Entry)
		}
	}

	if m.Client.Script != "" {
		scriptPath, err := ResolvePluginPath(pluginDir, m.Client.Script)
		if err != nil {
			return fmt.Errorf("plugin %q invalid client script: %w", m.ID, err)
		}
		if fi, err := os.Stat(scriptPath); err != nil || fi.IsDir() {
			return fmt.Errorf("plugin %q client script %q not found", m.ID, m.Client.Script)
		}
	}

	if m.Client.Style != "" {
		stylePath, err := ResolvePluginPath(pluginDir, m.Client.Style)
		if err != nil {
			return fmt.Errorf("plugin %q invalid client style: %w", m.ID, err)
		}
		if fi, err := os.Stat(stylePath); err != nil || fi.IsDir() {
			return fmt.Errorf("plugin %q client style %q not found", m.ID, m.Client.Style)
		}
	}

	return nil
}

// ResolvePluginPath safely resolves a relative path inside pluginDir, rejecting traversal.
func ResolvePluginPath(pluginDir, relPath string) (string, error) {
	if pluginDir == "" || relPath == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.ContainsRune(relPath, 0) {
		return "", fmt.Errorf("null byte in path")
	}

	norm := filepath.FromSlash(strings.ReplaceAll(relPath, "\\", "/"))
	if filepath.IsAbs(norm) {
		return "", fmt.Errorf("absolute path not allowed")
	}

	cleanDir := filepath.Clean(pluginDir)
	target := filepath.Clean(filepath.Join(cleanDir, norm))
	rel, err := filepath.Rel(cleanDir, target)
	if err != nil {
		return "", fmt.Errorf("rel check failed: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes plugin directory")
	}
	return target, nil
}
