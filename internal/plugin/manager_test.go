package plugin_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Klear-project/Eiga/internal/auth"
	"github.com/Klear-project/Eiga/internal/config"
	"github.com/Klear-project/Eiga/internal/library"
	"github.com/Klear-project/Eiga/internal/plugin"
	"github.com/Klear-project/Eiga/internal/server"
)

func writeTestPlugin(t *testing.T, root, id string, manifest plugin.Manifest, entryScript, clientJS, themeCSS string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}

	mBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), mBytes, 0644); err != nil {
		t.Fatal(err)
	}

	if manifest.Entry != "" && entryScript != "" {
		entryPath := filepath.Join(dir, manifest.Entry)
		if err := os.WriteFile(entryPath, []byte(entryScript), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if manifest.Client.Script != "" && clientJS != "" {
		if err := os.WriteFile(filepath.Join(dir, manifest.Client.Script), []byte(clientJS), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if manifest.Client.Style != "" && themeCSS != "" {
		if err := os.WriteFile(filepath.Join(dir, manifest.Client.Style), []byte(themeCSS), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPlugin_Discovery(t *testing.T) {
	pluginsDir := t.TempDir()

	writeTestPlugin(t, pluginsDir, "hello-plugin", plugin.Manifest{
		ID:          "hello-plugin",
		Name:        "Hello Plugin",
		Version:     "1.0.0",
		Description: "Test plugin",
		Entry:       "hook.sh",
		Hooks:       []string{"media.scanned"},
		Client: plugin.ClientConfig{
			Script: "client.js",
			Style:  "theme.css",
		},
	}, "#!/bin/sh\necho '{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"ok\":true}}'\n", "console.log('hi');", "body{}")

	// Invalid plugin directory (missing manifest.json) should be ignored gracefully
	if err := os.MkdirAll(filepath.Join(pluginsDir, "broken-plugin"), 0755); err != nil {
		t.Fatal(err)
	}

	mgr := plugin.NewManager(pluginsDir, true)
	if err := mgr.LoadPlugins(); err != nil {
		t.Fatalf("LoadPlugins failed: %v", err)
	}

	list := mgr.ListPlugins()
	if len(list) != 1 {
		t.Fatalf("expected 1 valid plugin, got %d", len(list))
	}
	if list[0].Manifest.ID != "hello-plugin" {
		t.Errorf("unexpected plugin ID %q", list[0].Manifest.ID)
	}
}

func TestPlugin_DispatchHook_Success(t *testing.T) {
	pluginsDir := t.TempDir()

	script := `#!/bin/sh
read -r req
echo '{"jsonrpc":"2.0","id":1,"result":{"notified":true}}'
`
	writeTestPlugin(t, pluginsDir, "notifier", plugin.Manifest{
		ID:      "notifier",
		Name:    "Notifier",
		Version: "1.0.0",
		Entry:   "notify.sh",
		Hooks:   []string{"playback.finish"},
	}, script, "", "")

	mgr := plugin.NewManager(pluginsDir, true)
	if err := mgr.LoadPlugins(); err != nil {
		t.Fatalf("LoadPlugins: %v", err)
	}

	res, err := mgr.DispatchHook("playback.finish", map[string]any{"media_id": "abc"})
	if err != nil {
		t.Fatalf("DispatchHook failed: %v", err)
	}

	var parsed struct {
		Notified bool `json:"notified"`
	}
	if err := json.Unmarshal(res, &parsed); err != nil {
		t.Fatalf("unmarshal result %q: %v", string(res), err)
	}
	if !parsed.Notified {
		t.Error("expected notified=true in JSON-RPC result")
	}
}

func TestPlugin_DispatchHook_TimeoutIsolation(t *testing.T) {
	pluginsDir := t.TempDir()

	// Hanging plugin script
	script := `#!/bin/sh
sleep 30
echo '{"jsonrpc":"2.0","id":1,"result":{"done":true}}'
`
	writeTestPlugin(t, pluginsDir, "slow-plugin", plugin.Manifest{
		ID:      "slow-plugin",
		Name:    "Slow Plugin",
		Version: "1.0.0",
		Entry:   "slow.sh",
		Hooks:   []string{"media.scanned"},
	}, script, "", "")

	mgr := plugin.NewManager(pluginsDir, true)
	if err := mgr.LoadPlugins(); err != nil {
		t.Fatalf("LoadPlugins: %v", err)
	}

	start := time.Now()
	_, err := mgr.DispatchHook("media.scanned", map[string]string{"id": "123"})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected timeout error from slow plugin, got nil")
	}
	if elapsed < 4*time.Second || elapsed > 8*time.Second {
		t.Errorf("expected ~5s timeout isolation, took %v", elapsed)
	}
}

func TestPlugin_AssetServing(t *testing.T) {
	tmp := t.TempDir()
	pluginsDir := filepath.Join(tmp, "plugins")

	writeTestPlugin(t, pluginsDir, "ui-mod", plugin.Manifest{
		ID:      "ui-mod",
		Name:    "UI Mod",
		Version: "1.0.0",
		Client: plugin.ClientConfig{
			Script: "client.js",
			Style:  "theme.css",
		},
	}, "", "window.eiga.registerTheme({id:'mod'});", "body { color: #fff; }")

	cfg := config.DefaultConfig()
	cfg.Database.Path = filepath.Join(tmp, "plugin_srv.db")
	cfg.Media.Root = filepath.Join(tmp, "empty-media")
	cfg.Plugins.Enabled = true
	cfg.Plugins.Directory = pluginsDir

	store, err := auth.OpenWithSecret(cfg.Database.Path, "secret")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	libMgr, err := library.NewManager(cfg.Media.Root, nil)
	if err != nil {
		t.Fatalf("open library: %v", err)
	}

	srv := server.NewServer(cfg, store, libMgr)

	// GET /api/plugins
	req := httptest.NewRequest(http.MethodGet, "/api/plugins", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/plugins status=%d body=%s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Plugins []struct {
			ID     string `json:"id"`
			Client struct {
				ScriptURL string `json:"script_url"`
				StyleURL  string `json:"style_url"`
			} `json:"client"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Plugins) != 1 || listResp.Plugins[0].Client.ScriptURL == "" || listResp.Plugins[0].Client.StyleURL == "" {
		t.Fatalf("unexpected /api/plugins response: %+v", listResp)
	}

	// Serve client.js
	req = httptest.NewRequest(http.MethodGet, "/api/plugins/ui-mod/assets/client.js", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "window.eiga.registerTheme({id:'mod'});" {
		t.Errorf("serve client.js failed: status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Serve theme.css
	req = httptest.NewRequest(http.MethodGet, "/api/plugins/ui-mod/assets/theme.css", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "body { color: #fff; }" {
		t.Errorf("serve theme.css failed: status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Path traversal must be rejected
	req = httptest.NewRequest(http.MethodGet, "/api/plugins/ui-mod/assets/../../etc/passwd", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("expected 400/403/404 for traversal, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/plugins/ui-mod/assets/..%2f..%2fetc/passwd", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Errorf("expected 400 or 403 for encoded traversal, got %d", rec.Code)
	}
}
