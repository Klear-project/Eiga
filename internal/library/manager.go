package library

import (
	"maps"
	"sync"
)

// Manager holds the scanned Library and category roots behind a read-write mutex
// so periodic and manual rescans can swap snapshots safely without blocking reads.
type Manager struct {
	mediaRoot   string
	overrides   map[string]string
	subCacheDir string

	mu    sync.RWMutex
	lib   Library
	roots map[string]string
}

// NewManager creates a Manager and performs an initial library scan.
func NewManager(mediaRoot string, overrides map[string]string) (*Manager, error) {
	return NewManagerWithCache(mediaRoot, overrides, "")
}

// NewManagerWithCache creates a Manager that also discovers cached subtitles from subCacheDir.
func NewManagerWithCache(mediaRoot string, overrides map[string]string, subCacheDir string) (*Manager, error) {
	m := &Manager{
		mediaRoot:   mediaRoot,
		overrides:   maps.Clone(overrides),
		subCacheDir: subCacheDir,
		roots:       make(map[string]string),
	}
	if _, err := m.Rescan(); err != nil {
		return nil, err
	}
	return m, nil
}

// Rescan re-resolves roots and scans all configured media categories.
func (m *Manager) Rescan() (Library, error) {
	roots, err := ResolveRoots(m.mediaRoot, m.overrides)
	if err != nil {
		return Library{}, err
	}
	lib, err := ScanWithCache(roots, m.subCacheDir)
	if err != nil {
		return Library{}, err
	}

	m.mu.Lock()
	m.roots = roots
	m.lib = lib
	m.mu.Unlock()
	return lib, nil
}

// Get returns the latest scanned Library snapshot.
func (m *Manager) Get() Library {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lib
}

// Root returns the resolved root directory for category, if configured.
func (m *Manager) Root(category string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.roots[category]
}

// SubtitleCacheDir returns the configured fallback subtitle cache directory.
func (m *Manager) SubtitleCacheDir() string {
	return m.subCacheDir
}

// FindItem returns the Item matching id across all categories.
func (m *Manager) FindItem(id string) (Item, bool) {
	lib := m.Get()
	for _, item := range lib.AllItems() {
		if item.ID == id {
			return item, true
		}
	}
	return Item{}, false
}
