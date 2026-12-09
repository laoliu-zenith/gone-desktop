package session

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"gone-desktop/config"
)

// prepareEnvironment exports every variable a Wayland client expects before
// any application is spawned. It must run before lumen.New, because the
// Wayland server binds its socket under $XDG_RUNTIME_DIR.
func prepareEnvironment(cfg *config.Config) error {
	runtimeDir, err := config.RuntimeDir()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		return fmt.Errorf("session: cannot determine HOME")
	}
	if os.Getenv("USER") == "" {
		if u, uerr := user.Current(); uerr == nil {
			_ = os.Setenv("USER", u.Username)
		}
	}

	// The XDG base directory variables must be present both for our own
	// autostart scan and for clients that read them from the environment.
	setDefault := func(key, value string) {
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
	setDefault("HOME", home)
	setDefault("XDG_CONFIG_HOME", config.ConfigHome())
	setDefault("XDG_DATA_HOME", config.DataHome())
	setDefault("XDG_CONFIG_DIRS", "/etc/xdg")
	setDefault("XDG_DATA_DIRS", "/usr/local/share:/usr/share")
	// Under sudo the SSH cookie belongs to the original user; export its
	// location so autostarted X11 clients can authenticate too.
	if os.Getenv("XAUTHORITY") == "" {
		if user := os.Getenv("SUDO_USER"); user != "" && user != "root" {
			setDefault("XAUTHORITY", filepath.Join("/home", user, ".Xauthority"))
		}
	}

	_ = os.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	_ = os.Setenv("XDG_SESSION_TYPE", "wayland")
	_ = os.Setenv("XDG_CURRENT_DESKTOP", "gone-desktop")
	_ = os.Setenv("XDG_SESSION_DESKTOP", "gone-desktop")
	_ = os.Setenv("DESKTOP_SESSION", "gone-desktop")
	_ = os.Setenv("WAYLAND_DISPLAY", chooseSocket(cfg))

	// User-provided overrides are applied last so they can adjust any of
	// the values above. os.ExpandEnv lets them reference earlier variables.
	for k, v := range cfg.Environment {
		if k == "" || strings.Contains(k, "=") || strings.ContainsRune(k, 0) {
			return fmt.Errorf("session: invalid environment key %q", k)
		}
		if err := os.Setenv(k, os.ExpandEnv(v)); err != nil {
			return fmt.Errorf("session: set %s: %w", k, err)
		}
	}
	return nil
}

// chooseSocket picks a Wayland socket name that is not already occupied. The
// configured name is tried first; on collision we walk wayland-0..31 just as
// the server does, so $WAYLAND_DISPLAY always points at the real socket.
func chooseSocket(cfg *config.Config) string {
	name := strings.TrimSpace(cfg.Socket)
	if name == "" {
		name = "wayland-0"
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	free := func(n string) bool {
		if strings.ContainsRune(n, '/') {
			return true // let the server handle a full path
		}
		_, err := os.Lstat(filepath.Join(dir, n))
		return os.IsNotExist(err)
	}
	if free(name) {
		return name
	}
	for i := 0; i < 32; i++ {
		candidate := fmt.Sprintf("wayland-%d", i)
		if candidate != name && free(candidate) {
			return candidate
		}
	}
	return name
}

// waitForWaylandSocket waits until the compositor has created the socket
// advertised by $WAYLAND_DISPLAY. Clients started before this point fail with
// "Failed to create wl_display (No such file or directory)".
func waitForWaylandSocket(timeout time.Duration) bool {
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		return false
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	if filepath.IsAbs(name) {
		dir = ""
	}
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}
