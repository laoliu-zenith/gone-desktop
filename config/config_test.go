package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if c.Workspaces != 4 || c.PanelHeight != 32 || c.Socket != "wayland-0" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	c := Default()
	c.PanelHeight = 48
	c.Keybindings["quit"] = "Ctrl+Q"
	c.Environment["MOZ_ENABLE_WAYLAND"] = "1"
	if err := SaveFile(path, c); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}
	got, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if got.PanelHeight != 48 || got.Keybindings["quit"] != "Ctrl+Q" {
		t.Fatalf("round trip lost values: %+v", got)
	}
	// A key absent from the file must keep its default.
	if got.Keybindings["terminal"] != "Super+Return" {
		t.Fatalf("missing key lost its default: %v", got.Keybindings)
	}
	if got.Environment["MOZ_ENABLE_WAYLAND"] != "1" {
		t.Fatalf("round trip lost environment: %v", got.Environment)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	c, err := LoadFile(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if c.Version != Version || c.Autostart != true {
		t.Fatalf("expected defaults, got %+v", c)
	}
}

func TestParseColor(t *testing.T) {
	cases := map[string][4]uint8{
		"#fff":      {255, 255, 255, 255},
		"#00000080": {0, 0, 0, 128},
		"#58a6ff":   {88, 166, 255, 255},
	}
	for in, want := range cases {
		r, g, b, a, err := ParseColor(in)
		if err != nil {
			t.Fatalf("ParseColor(%q): %v", in, err)
		}
		if got := [4]uint8{r, g, b, a}; got != want {
			t.Errorf("ParseColor(%q) = %v, want %v", in, got, want)
		}
	}
	if _, _, _, _, err := ParseColor("red"); err == nil {
		t.Error("expected an error for a non-hex colour")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	c := Default()
	c.Workspaces = 0
	if err := c.Validate(); err == nil {
		t.Error("expected workspaces=0 to be rejected")
	}
	c = Default()
	c.Socket = "../wayland-0"
	if err := c.Validate(); err == nil {
		t.Error("expected a socket with a slash to be rejected")
	}
	c = Default()
	c.Background = "not-a-colour"
	if err := c.Validate(); err == nil {
		t.Error("expected an invalid colour to be rejected")
	}
}

func TestCloneIsDeep(t *testing.T) {
	c := Default()
	clone := c.Clone()
	clone.Keybindings["quit"] = "Super+X"
	clone.Environment["K"] = "V"
	if c.Keybindings["quit"] == "Super+X" || len(c.Environment) != 0 {
		t.Fatal("Clone shared a map with the original")
	}
}

func TestConfigHomeRespectsEnv(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "xdg"))
	want := os.Getenv("XDG_CONFIG_HOME")
	if got := ConfigHome(); got != want {
		t.Fatalf("ConfigHome = %q, want %q", got, want)
	}
}
