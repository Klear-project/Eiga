package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	defaultHookTimeout  = 5 * time.Second
	maxPluginOutputSize = 1 << 20 // 1 MiB
)

// Manager discovers plugins and executes backend lifecycle hooks in isolated subprocesses.
type Manager struct {
	pluginsDir string
	enabled    bool
	timeout    time.Duration
	seq        atomic.Int64

	mu      sync.RWMutex
	plugins []Plugin
	byID    map[string]Plugin
}

// NewManager creates a Manager targeting pluginsDir.
func NewManager(pluginsDir string, enabled bool) *Manager {
	return &Manager{
		pluginsDir: pluginsDir,
		enabled:    enabled,
		timeout:    defaultHookTimeout,
		byID:       make(map[string]Plugin),
	}
}

// LoadPlugins scans pluginsDir for valid plugin subdirectories containing manifest.json.
func (m *Manager) LoadPlugins() error {
	if !m.enabled {
		m.mu.Lock()
		m.plugins = nil
		m.byID = make(map[string]Plugin)
		m.mu.Unlock()
		return nil
	}

	entries, err := os.ReadDir(m.pluginsDir)
	if errors.Is(err, os.ErrNotExist) {
		m.mu.Lock()
		m.plugins = nil
		m.byID = make(map[string]Plugin)
		m.mu.Unlock()
		return nil
	}
	if err != nil {
		return fmt.Errorf("read plugins directory: %w", err)
	}

	var loaded []Plugin
	byID := make(map[string]Plugin)

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(m.pluginsDir, entry.Name())
		manifest, err := loadManifest(dir)
		if err != nil {
			log.Printf("skip invalid plugin in %q: %v", dir, err)
			continue
		}
		if _, dup := byID[manifest.ID]; dup {
			log.Printf("skip duplicate plugin id %q in %q", manifest.ID, dir)
			continue
		}
		p := Plugin{
			Manifest: manifest,
			Dir:      dir,
		}
		loaded = append(loaded, p)
		byID[manifest.ID] = p
	}

	sort.Slice(loaded, func(i, j int) bool {
		return loaded[i].Manifest.ID < loaded[j].Manifest.ID
	})

	m.mu.Lock()
	m.plugins = loaded
	m.byID = byID
	m.mu.Unlock()
	return nil
}

// ListPlugins returns a snapshot of currently loaded plugins.
func (m *Manager) ListPlugins() []Plugin {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Plugin, len(m.plugins))
	copy(out, m.plugins)
	return out
}

// GetPlugin returns a loaded plugin by ID.
func (m *Manager) GetPlugin(id string) (Plugin, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	p, ok := m.byID[id]
	return p, ok
}

// DispatchHook executes all plugins subscribed to hook in isolated child processes
// with a strict timeout. Returns the last non-empty JSON-RPC result and any errors.
func (m *Manager) DispatchHook(hook string, params any) ([]byte, error) {
	if !m.enabled {
		return nil, nil
	}

	m.mu.RLock()
	var targets []Plugin
	for _, p := range m.plugins {
		if p.Manifest.Entry == "" {
			continue
		}
		for _, h := range p.Manifest.Hooks {
			if h == hook {
				targets = append(targets, p)
				break
			}
		}
	}
	m.mu.RUnlock()

	if len(targets) == 0 {
		return nil, nil
	}

	var lastResult []byte
	var errs []error

	for _, p := range targets {
		res, err := m.runPluginHook(p, hook, params)
		if err != nil {
			log.Printf("plugin %q hook %q failed: %v", p.Manifest.ID, hook, err)
			errs = append(errs, fmt.Errorf("plugin %s: %w", p.Manifest.ID, err))
			continue
		}
		if len(res) > 0 {
			lastResult = res
		}
	}

	if len(errs) > 0 {
		return lastResult, errors.Join(errs...)
	}
	return lastResult, nil
}

func (m *Manager) runPluginHook(p Plugin, hook string, params any) ([]byte, error) {
	entryPath, err := ResolvePluginPath(p.Dir, p.Manifest.Entry)
	if err != nil {
		return nil, err
	}

	reqBody, err := json.Marshal(RPCRequest{
		JSONRPC: "2.0",
		ID:      m.seq.Add(1),
		Method:  hook,
		Params:  params,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal rpc request: %w", err)
	}
	reqBody = append(reqBody, '\n')

	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, entryPath)
	cmd.Dir = p.Dir
	cmd.Stdin = bytes.NewReader(reqBody)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 500 * time.Millisecond

	var stdout, stderr limitedBuffer
	stdout.limit = maxPluginOutputSize
	stderr.limit = 16 * 1024
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("hook timed out after %s", m.timeout)
		}
		return nil, fmt.Errorf("execution failed (%w): %s", err, bytes.TrimSpace(stderr.Bytes()))
	}

	rawOut := bytes.TrimSpace(stdout.Bytes())
	if len(rawOut) == 0 {
		return nil, nil
	}

	// If multiple lines were written, parse the first valid JSON-RPC object or full payload.
	var resp RPCResponse
	if err := json.Unmarshal(rawOut, &resp); err != nil {
		return nil, fmt.Errorf("invalid json-rpc output: %w", err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("rpc error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	return resp.Result, nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() < l.limit {
		remain := l.limit - l.buf.Len()
		if len(p) > remain {
			_, _ = l.buf.Write(p[:remain])
			return len(p), nil
		}
		_, _ = l.buf.Write(p)
	}
	return len(p), nil
}

func (l *limitedBuffer) Bytes() []byte {
	return l.buf.Bytes()
}

var _ io.Writer = (*limitedBuffer)(nil)
