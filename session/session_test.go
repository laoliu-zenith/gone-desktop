package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gone-desktop/config"
	"lumen/core"
)

func TestParseExec(t *testing.T) {
	got := parseExec(`/usr/bin/app --name "hello world" %f -x%%`)
	want := []string{"/usr/bin/app", "--name", "hello world", "-x%"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("parseExec = %q, want %q", got, want)
	}
}

func TestParseBinding(t *testing.T) {
	cases := map[string]struct {
		mods uint32
		key  uint32
	}{
		"Super+Q":      {core.ModSuper, 'q'},
		"Alt+F4":       {core.ModAlt, keyF4},
		"Ctrl+Alt+T":   {core.ModControl | core.ModAlt, 't'},
		"Super+Return": {core.ModSuper, keyReturn},
	}
	for in, want := range cases {
		mods, key, ok := parseBinding(in)
		if !ok || mods != want.mods || key != want.key {
			t.Errorf("parseBinding(%q) = (%d,%d,%v), want (%d,%d,true)", in, mods, key, ok, want.mods, want.key)
		}
	}
	if _, _, ok := parseBinding("Nonsense+Q"); ok {
		t.Error("expected an unknown modifier to be rejected")
	}
}

func TestParseDesktopFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.desktop")
	body := `[Desktop Entry]
Type=Application
Name=Demo
Exec=/usr/bin/demo --flag %U
OnlyShowIn=gone-desktop;GNOME;
X-GNOME-Autostart-enabled=true
TryExec=/usr/bin/demo
`
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	e, err := parseDesktopFile(path)
	if err != nil {
		t.Fatalf("parseDesktopFile: %v", err)
	}
	if e.Name != "Demo" || len(e.Exec) != 2 || e.Exec[1] != "--flag" {
		t.Fatalf("unexpected entry: %+v", e)
	}
	if !e.Enabled || len(e.OnlyShowIn) != 2 {
		t.Fatalf("unexpected flags: %+v", e)
	}
}

func TestShouldAutostart(t *testing.T) {
	t.Setenv("XDG_CURRENT_DESKTOP", "gone-desktop")
	base := Entry{Exec: []string{"app"}, Enabled: true}
	if !shouldAutostart(base) {
		t.Error("plain entry should autostart")
	}
	disabled := base
	disabled.Enabled = false
	if shouldAutostart(disabled) {
		t.Error("disabled entry must not autostart")
	}
	wrongDesktop := base
	wrongDesktop.OnlyShowIn = []string{"GNOME"}
	if shouldAutostart(wrongDesktop) {
		t.Error("OnlyShowIn mismatch must not autostart")
	}
	excluded := base
	excluded.NotShowIn = []string{"gone-desktop"}
	if shouldAutostart(excluded) {
		t.Error("NotShowIn match must not autostart")
	}
	missingTryExec := base
	missingTryExec.TryExec = "/definitely/not/a/real/binary"
	if shouldAutostart(missingTryExec) {
		t.Error("missing TryExec must not autostart")
	}
}

func TestShellLayer(t *testing.T) {
	cfg := config.Default()
	b := newShellLayer(core.Size{W: 640, H: 480}, cfg)
	if b.Width != 640 || b.Height != 480 || len(b.Data) != 640*480*4 {
		t.Fatalf("unexpected buffer geometry: %dx%d len=%d", b.Width, b.Height, len(b.Data))
	}
	if b.Pixel(0, 0).A == 0 {
		t.Error("panel top-left pixel should be opaque")
	}
	if b.Pixel(0, 479).A != 0 {
		t.Error("area below the panel should stay transparent")
	}
}

func TestHandleShortcutQuit(t *testing.T) {
	s := &Session{cfg: config.Default(), quitCh: make(chan struct{})}
	e := core.Event{Kind: core.EventKey, Key: core.KeyEvent{
		State: core.KeyPressed,
		Mods:  core.ModSuper,
		Key:   'Q',
	}}
	if !s.HandleEvent(e) {
		t.Fatal("Super+Q should be handled")
	}
	select {
	case <-s.quitCh:
	default:
		t.Fatal("Super+Q should request a quit")
	}
}

func TestParseExecSingleQuotes(t *testing.T) {
	got := parseExec(`sh -c 'IM_CONFIG_CHECK_ENV=1 im-launch true'`)
	want := []string{"sh", "-c", "IM_CONFIG_CHECK_ENV=1 im-launch true"}
	if len(got) != len(want) {
		t.Fatalf("parseExec = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseExec[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
