// Package config implements gone-desktop's JSON configuration.
//
// The configuration lives at $XDG_CONFIG_HOME/gone-desktop/config.json
// (normally ~/.config/gone-desktop/config.json). Loading never fails just
// because the file is absent: a complete, usable Default is returned. Only
// keys present in the file override defaults, so a small hand-written file
// remains valid as the desktop evolves.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Version is the on-disk configuration format version.
const Version = 1

// Config is the complete desktop configuration. Every field has a sensible
// default (see Default), so callers may pass a partially filled struct to
// Save and the missing fields will be normalised by Validate.
type Config struct {
	Version int `json:"version"`

	// Programs launched by global shortcuts.
	Terminal string `json:"terminal"` // Super+Return
	Launcher string `json:"launcher"` // Super+D (empty disables)

	// Compositor backend selection. These map directly to lumen.Options.
	PreferGPU bool   `json:"prefer_gpu"`
	Socket    string `json:"socket"` // Wayland socket name, e.g. wayland-0
	Headless  bool   `json:"headless"`

	// VT is the virtual terminal to take over: "auto", "ttyN", "N" or "".
	// An empty value disables VT hand-over (useful inside an existing session).
	VT string `json:"vt"`

	Workspaces  int `json:"workspaces"`
	PanelHeight int `json:"panel_height"`

	// Background and Accent are CSS-style hex colours (#RGB, #RRGGBB,
	// #RGBA or #RRGGBBAA).
	Background string `json:"background"`
	Accent     string `json:"accent"`

	Autostart bool `json:"autostart"`

	// Keybindings maps action names to "Modifier+Key" strings. Recognised
	// actions: quit, close, terminal, launcher, workspace_next,
	// workspace_prev and workspace_1 ... workspace_N.
	Keybindings map[string]string `json:"keybindings"`

	// Environment is exported into the session and all autostarted apps.
	Environment map[string]string `json:"environment"`

	LogLevel string `json:"log_level"` // debug, info, warn, error
}

// Default returns a fresh configuration populated with sensible defaults.
func Default() *Config {
	kb := map[string]string{
		"quit":           "Super+Q",
		"close":          "Alt+F4",
		"terminal":       "Super+Return",
		"launcher":       "Super+D",
		"workspace_next": "Super+Right",
		"workspace_prev": "Super+Left",
	}
	for i := 1; i <= 4; i++ {
		kb[fmt.Sprintf("workspace_%d", i)] = fmt.Sprintf("Super+%d", i)
	}
	return &Config{
		Version:     Version,
		Terminal:    "xterm",
		Launcher:    "dmenu_run",
		PreferGPU:   true,
		Socket:      "wayland-0",
		Headless:    false,
		VT:          "auto",
		Workspaces:  4,
		PanelHeight: 32,
		Background:  "#181a20",
		Accent:      "#58a6ff",
		Autostart:   true,
		Keybindings: kb,
		Environment: map[string]string{},
		LogLevel:    "info",
	}
}

// ConfigHome returns $XDG_CONFIG_HOME, falling back to ~/.config.
func ConfigHome() string {
	if d := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join("/tmp", "gone-desktop-config")
	}
	return filepath.Join(home, ".config")
}

// DataHome returns $XDG_DATA_HOME, falling back to ~/.local/share.
func DataHome() string {
	if d := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join("/tmp", "gone-desktop-data")
	}
	return filepath.Join(home, ".local", "share")
}

// ConfigDirs returns the system configuration directories in the order
// defined by the XDG base directory specification.
func ConfigDirs() []string {
	raw := strings.TrimSpace(os.Getenv("XDG_CONFIG_DIRS"))
	if raw == "" {
		raw = "/etc/xdg"
	}
	var out []string
	for _, d := range filepath.SplitList(raw) {
		if d = strings.TrimSpace(d); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// RuntimeDir returns the per-user runtime directory. It creates the
// directory with mode 0700 when necessary, as required by the XDG spec.
func RuntimeDir() (string, error) {
	var dir string
	if d := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); d != "" {
		dir = d
	} else {
		uid := os.Getuid()
		// logind's conventional location. Fall back to /tmp so the
		// compositor still works without a running logind.
		dir = fmt.Sprintf("/run/user/%d", uid)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			dir = filepath.Join(os.TempDir(), fmt.Sprintf("gone-desktop-%d", uid))
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("config: create runtime dir %q: %w", dir, err)
	}
	if st, err := os.Stat(dir); err != nil {
		return "", fmt.Errorf("config: stat runtime dir %q: %w", dir, err)
	} else if !st.IsDir() {
		return "", fmt.Errorf("config: runtime path %q is not a directory", dir)
	} else if st.Mode().Perm()&0077 != 0 {
		// A group/world-writable runtime dir is a security hazard for
		// Wayland sockets; refuse it instead of silently using it.
		return "", fmt.Errorf("config: runtime dir %q has unsafe mode %o", dir, st.Mode().Perm())
	}
	return dir, nil
}

// Path returns the location of the user's config.json.
func Path() string { return filepath.Join(ConfigHome(), "gone-desktop", "config.json") }

// Load reads the user configuration. A missing file is not an error; the
// returned value is a usable Default.
func Load() (*Config, error) { return LoadFile(Path()) }

// LoadFile reads path. Defaults are decoded into first, so absent keys keep
// their default values. An explicitly null map disables that map's defaults.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("config: read %q: %w", path, err)
	}
	cfg := Default()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config: parse %q: %w", path, err)
	}
	if cfg.Version == 0 {
		cfg.Version = Version
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config: %q: %w", path, err)
	}
	return cfg, nil
}

// Save writes cfg to Path using an atomic rename so a crash cannot leave a
// truncated configuration behind.
func Save(cfg *Config) error { return SaveFile(Path(), cfg) }

// SaveFile writes cfg to path atomically.
func SaveFile(path string, cfg *Config) error {
	if cfg == nil {
		return errors.New("config: nil Config")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("config: create %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return fmt.Errorf("config: temp file in %q: %w", dir, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0644); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("config: write %q: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: rename %q -> %q: %w", tmpName, path, err)
	}
	return nil
}

// Validate checks values that would otherwise cause confusing failures at
// runtime. Zero values are replaced by defaults where that is unambiguous.
func (c *Config) Validate() error {
	if c == nil {
		return errors.New("nil Config")
	}
	if c.Version <= 0 {
		c.Version = Version
	}
	if c.Version > Version {
		return fmt.Errorf("unsupported config version %d (expected <= %d)", c.Version, Version)
	}
	if c.Socket == "" {
		c.Socket = "wayland-0"
	}
	if strings.ContainsRune(c.Socket, '/') || strings.ContainsAny(c.Socket, "\x00 ") {
		return fmt.Errorf("invalid socket name %q", c.Socket)
	}
	if c.Terminal == "" {
		c.Terminal = Default().Terminal
	}
	if c.Workspaces < 1 || c.Workspaces > 32 {
		return fmt.Errorf("workspaces must be between 1 and 32, got %d", c.Workspaces)
	}
	if c.PanelHeight < 16 || c.PanelHeight > 256 {
		return fmt.Errorf("panel_height must be between 16 and 256, got %d", c.PanelHeight)
	}
	if _, _, _, _, err := ParseColor(c.Background); err != nil {
		return fmt.Errorf("background: %w", err)
	}
	if _, _, _, _, err := ParseColor(c.Accent); err != nil {
		return fmt.Errorf("accent: %w", err)
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("invalid log_level %q", c.LogLevel)
	}
	for action, binding := range c.Keybindings {
		if binding == "" {
			return fmt.Errorf("keybinding %q is empty", action)
		}
	}
	return nil
}

// Clone returns a deep copy so callers can modify a config without touching
// the original (for example when applying a per-session override).
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	out := *c
	out.Keybindings = make(map[string]string, len(c.Keybindings))
	for k, v := range c.Keybindings {
		out.Keybindings[k] = v
	}
	out.Environment = make(map[string]string, len(c.Environment))
	for k, v := range c.Environment {
		out.Environment[k] = v
	}
	return &out
}

// ParseColor parses a CSS-style hex colour and returns its 8-bit channels.
// Accepted forms: #RGB, #RGBA, #RRGGBB and #RRGGBBAA.
func ParseColor(s string) (r, g, b, a uint8, err error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return 0, 0, 0, 0, fmt.Errorf("colour %q must start with '#'", s)
	}
	s = s[1:]
	expand := func(v string) (uint8, error) {
		n, e := strconv.ParseUint(v, 16, 8)
		if e != nil {
			return 0, fmt.Errorf("invalid hexadecimal colour %q", "#"+s)
		}
		return uint8(n), nil
	}
	switch len(s) {
	case 3, 4:
		r, err = expand(string(s[0]) + string(s[0]))
		if err != nil {
			return
		}
		g, err = expand(string(s[1]) + string(s[1]))
		if err != nil {
			return
		}
		b, err = expand(string(s[2]) + string(s[2]))
		if err != nil {
			return
		}
		a = 255
		if len(s) == 4 {
			a, err = expand(string(s[3]) + string(s[3]))
		}
	case 6, 8:
		r, err = expand(s[0:2])
		if err != nil {
			return
		}
		g, err = expand(s[2:4])
		if err != nil {
			return
		}
		b, err = expand(s[4:6])
		if err != nil {
			return
		}
		a = 255
		if len(s) == 8 {
			a, err = expand(s[6:8])
		}
	default:
		err = fmt.Errorf("colour %q must have 3, 4, 6 or 8 hex digits", "#"+s)
	}
	return
}
