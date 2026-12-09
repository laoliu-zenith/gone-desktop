package session

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"gone-desktop/config"
)

// Entry is the subset of a freedesktop.org Desktop Entry that matters for
// autostarting applications under a Wayland compositor.
type Entry struct {
	File       string
	Name       string
	Exec       []string // already tokenised, with field codes removed
	TryExec    string
	Hidden     bool
	NoDisplay  bool
	Terminal   bool
	OnlyShowIn []string
	NotShowIn  []string
	Enabled    bool // X-GNOME-Autostart-enabled, default true
}

// ScanAutostart reads .desktop files from the standard autostart directories.
// System entries are read first and user entries override them by file name,
// matching the XDG autostart specification. The result is sorted by Name for
// deterministic startup order.
func ScanAutostart() []Entry {
	var dirs []string
	for _, d := range config.ConfigDirs() {
		dirs = append(dirs, filepath.Join(d, "autostart"))
	}
	dirs = append(dirs, filepath.Join(config.ConfigHome(), "autostart"))

	entries := make(map[string]Entry)
	for _, dir := range dirs {
		fis, err := os.ReadDir(dir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				logf("warn: autostart dir %s: %v", dir, err)
			}
			continue
		}
		for _, fi := range fis {
			if fi.IsDir() || !strings.HasSuffix(fi.Name(), ".desktop") {
				continue
			}
			path := filepath.Join(dir, fi.Name())
			e, err := parseDesktopFile(path)
			if err != nil {
				logf("warn: autostart entry %s: %v", path, err)
				continue
			}
			entries[fi.Name()] = e
		}
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// parseDesktopFile parses the [Desktop Entry] group of path.
func parseDesktopFile(path string) (Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()

	lines, err := readLogicalLines(f)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{File: path, Name: strings.TrimSuffix(filepath.Base(path), ".desktop"), Enabled: true}
	inGroup := false
	for _, line := range lines {
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inGroup = line == "[Desktop Entry]"
			continue
		}
		if !inGroup {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		// Locale-specific variants such as Name[fr_FR] are ignored in
		// favour of the untranslated value.
		if strings.Contains(key, "[") {
			continue
		}
		switch key {
		case "Name":
			if value != "" {
				e.Name = value
			}
		case "Exec":
			e.Exec = parseExec(value)
		case "TryExec":
			e.TryExec = value
		case "Hidden":
			e.Hidden = parseBool(value)
		case "NoDisplay":
			e.NoDisplay = parseBool(value)
		case "Terminal":
			e.Terminal = parseBool(value)
		case "X-GNOME-Autostart-enabled":
			e.Enabled = parseBool(value)
		case "OnlyShowIn":
			e.OnlyShowIn = splitList(value)
		case "NotShowIn":
			e.NotShowIn = splitList(value)
		}
	}
	return e, nil
}

// readLogicalLines joins lines ending in a backslash, as Desktop Entry
// values are allowed to continue on the following line.
func readLogicalLines(f *os.File) ([]string, error) {
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 4096), 1024*1024)
	var out []string
	var pending strings.Builder
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		continued := strings.HasSuffix(line, "\\")
		if continued {
			line = strings.TrimSpace(strings.TrimSuffix(line, "\\"))
		}
		pending.WriteString(line)
		if !continued {
			out = append(out, pending.String())
			pending.Reset()
		}
	}
	if pending.Len() > 0 {
		out = append(out, pending.String())
	}
	return out, scanner.Err()
}

func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes", "1":
		return true
	}
	return false
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ";") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parseExec tokenises an Exec line and removes desktop-entry field codes.
// File-list codes (%f, %F, %u, %U, %i) are dropped because autostart has no
// file arguments; %c and %k (translated name and icon) are dropped likewise.
func parseExec(raw string) []string {
	var tokens []string
	var cur strings.Builder
	var quote byte // 0, '\'' or '"'
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case escaped:
			cur.WriteByte(ch)
			escaped = false
		case ch == '\\':
			escaped = true
		case quote != 0 && ch == quote:
			quote = 0
		case quote == 0 && (ch == '"' || ch == '\''):
			quote = ch
		case quote == 0 && (ch == ' ' || ch == '\t'):
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	flush()

	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		var b strings.Builder
		for i := 0; i < len(token); i++ {
			if token[i] != '%' || i+1 >= len(token) {
				b.WriteByte(token[i])
				continue
			}
			i++
			if token[i] == '%' {
				b.WriteByte('%')
			}
			// All other field codes are intentionally dropped.
		}
		if s := b.String(); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// shouldAutostart applies Hidden, OnlyShowIn/NotShowIn and TryExec checks.
func shouldAutostart(e Entry) bool {
	if e.Hidden || !e.Enabled || len(e.Exec) == 0 {
		return false
	}
	// DesktopNames in the session entry is "gone-desktop"; honour both
	// that and the conventional uppercase XDG name.
	current := strings.FieldsFunc(os.Getenv("XDG_CURRENT_DESKTOP"), func(r rune) bool {
		return r == ':' || r == ';'
	})
	matches := func(list []string) bool {
		for _, want := range list {
			for _, have := range current {
				if strings.EqualFold(strings.TrimSpace(have), strings.TrimSpace(want)) {
					return true
				}
			}
		}
		return false
	}
	if len(e.OnlyShowIn) > 0 && !matches(e.OnlyShowIn) {
		return false
	}
	if len(e.NotShowIn) > 0 && matches(e.NotShowIn) {
		return false
	}
	if e.TryExec != "" && !executableExists(e.TryExec) {
		return false
	}
	return true
}

func executableExists(name string) bool {
	if strings.ContainsRune(name, '/') {
		st, err := os.Stat(name)
		return err == nil && st.Mode().Perm()&0111 != 0
	}
	path, err := exec.LookPath(name)
	return err == nil && path != ""
}

// ensureSessionBus starts a private session bus when the environment has
// none. Many autostart entries (GNOME/Qt applets) fail without it.
func ensureSessionBus(env []string) []string {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return env
	}
	out, err := exec.Command("dbus-daemon", "--session", "--fork", "--print-address=1", "--print-pid=1").Output()
	if err != nil {
		logf("warn: autostart: no session bus: %v", err)
		return env
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	address := ""
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "unix:") || strings.HasPrefix(line, "tcp:") {
			address = line
			break
		}
	}
	if address == "" {
		logf("warn: autostart: dbus-daemon returned no address")
		return env
	}
	logf("autostart: started session bus %s", address)
	return append(env, "DBUS_SESSION_BUS_ADDRESS="+address)
}

// autostartDeny lists entries known to be irrelevant or broken under this
// minimal compositor. im-launch reconfigures the system input method through
// privileged helpers and cannot work in an unprivileged Wayland session.
var autostartDeny = map[string]bool{
	"im-launch":            true, // privileged input-method reconfiguration
	"pipewire-xrdp":        true, // SPICE/XRDP plumbing this compositor does not use
	"snap-userd-autostart": true, // snap user daemon, irrelevant here
	"spice-vdagent":        true, // SPICE guest agent, no SPICE channel
	"update-notifier":      true, // Ubuntu package notifier, needs a full shell
	"user-dirs-update-gtk": true,
	"xdg-user-dirs":        true,
	"xdg-user-dirs-kde":    true,
}

// StartAutostart spawns the enabled entries as children of the session. The
// returned commands are handed to StopAutostart during teardown.
func StartAutostart(entries []Entry) []*exec.Cmd {
	home := os.Getenv("HOME")
	env := ensureSessionBus(os.Environ())
	var cmds []*exec.Cmd
	for _, e := range entries {
		if !shouldAutostart(e) || !executableExists(e.Exec[0]) {
			continue
		}
		base := filepath.Base(e.Exec[0])
		if autostartDeny[base] || autostartDeny[strings.TrimSuffix(filepath.Base(e.File), ".desktop")] {
			logf("autostart: skip %s (unsupported in this session)", e.Name)
			continue
		}
		if base == "pkexec" || base == "gksu" {
			logf("autostart: skip %s (requires interactive authorisation)", e.Name)
			continue
		}
		cmd := exec.Command(e.Exec[0], e.Exec[1:]...)
		cmd.Env = env
		if home != "" {
			cmd.Dir = home
		}
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			logf("warn: autostart %s: %v", e.Name, err)
			continue
		}
		logf("autostart: %s (pid %d)", e.Name, cmd.Process.Pid)
		cmds = append(cmds, cmd)
	}
	return cmds
}

// StopAutostart asks autostarted applications to exit and reaps them, with a
// short grace period before sending SIGKILL.
func StopAutostart(cmds []*exec.Cmd) {
	if len(cmds) == 0 {
		return
	}
	for _, cmd := range cmds {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	done := make(chan struct{})
	go func() {
		for _, cmd := range cmds {
			_ = cmd.Wait()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		for _, cmd := range cmds {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
		<-done
	}
}

// AutostartEntryFromArgs is a small helper for tests and for the --run
// command-line flag: it builds an Entry from an already tokenised argv.
func AutostartEntryFromArgs(name string, argv ...string) (Entry, error) {
	if len(argv) == 0 {
		return Entry{}, fmt.Errorf("empty command for %s", name)
	}
	return Entry{Name: name, Exec: argv, Enabled: true}, nil
}
