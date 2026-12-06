package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumen/core"
)

func TestFilterCatalog(t *testing.T) {
	got := filterCatalog(builtinCatalog, "fire")
	if len(got) == 0 || got[0].Package != "firefox-esr" {
		t.Fatalf("filter = %+v", got)
	}
	if got := filterCatalog(builtinCatalog, "PYTHON"); len(got) != 1 || got[0].Package != "python3" {
		t.Fatalf("case-insensitive filter = %+v", got)
	}
	if got := filterCatalog(builtinCatalog, ""); len(got) != len(builtinCatalog) {
		t.Fatal("empty query should return the full catalog")
	}
}

func TestLoadCatalogFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "apps.json")
	data := `[{"name":"Test App","package":"test-app","description":"demo","category":"Test"}]`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GONE_APPS_CATALOG", path)
	t.Setenv("XDG_DATA_HOME", dir)
	apps := loadCatalog()
	if len(apps) != 1 || apps[0].Package != "test-app" {
		t.Fatalf("loadCatalog = %+v", apps)
	}
}

func TestTrimLastRune(t *testing.T) {
	if got := trimLastRune("ab世"); got != "ab" {
		t.Fatalf("trimLastRune = %q", got)
	}
	if got := trimLastRune(""); got != "" {
		t.Fatalf("trimLastRune(empty) = %q", got)
	}
}

// TestStoreInstall verifies the marketplace calls toge without blocking on
// its interactive confirmation prompt.
func TestStoreInstall(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "called")
	script := "#!/bin/sh\nprintf '%s' \"$*\" > " + marker + "\nprintf 'ok\\n'\n"
	if err := os.WriteFile(filepath.Join(dir, "toge"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	sh := New(&fakeCompositor{}, nil)
	store := NewStore(sh)
	store.install(AppInfo{Name: "curl", Package: "curl"})

	var called string
	for i := 0; i < 200; i++ {
		if data, err := os.ReadFile(marker); err == nil {
			called = string(data)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if called != "install curl" {
		t.Fatalf("toge called with %q, want %q", called, "install curl")
	}
	store.mu.Lock()
	status := store.status
	store.mu.Unlock()
	if !strings.Contains(status, "Installed curl") {
		t.Fatalf("status = %q", status)
	}
}

func TestStoreSelectionBounds(t *testing.T) {
	sh := New(&fakeCompositor{}, nil)
	store := NewStore(sh)
	store.HandleEvent(core.Event{Kind: core.EventKey, Key: core.KeyEvent{Key: keyDown, State: core.KeyPressed}})
	if store.selection != 1 {
		t.Fatalf("selection = %d, want 1", store.selection)
	}
	store.query = "zzzznomatch"
	store.HandleEvent(core.Event{Kind: core.EventKey, Key: core.KeyEvent{Key: keyDown, State: core.KeyPressed}})
	if store.selection != 0 {
		t.Fatalf("empty result selection = %d, want 0", store.selection)
	}
}
