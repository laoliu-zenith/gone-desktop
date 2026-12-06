package session

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"gone-desktop/config"
	"lumen/core"
)

// newShellLayer builds the buffer drawn on top of all client surfaces. It is
// deliberately kept simple: a top panel, a workspace indicator and the
// brand label. Everything is composed with core.Buffer so no font or image
// library is required.
func newShellLayer(size core.Size, cfg *config.Config) *core.Buffer {
	b := core.NewBuffer(size.W, size.H, core.FormatARGB8888)
	if size.W <= 0 || size.H <= 0 {
		return b
	}
	panel := cfg.PanelHeight
	if panel > size.H {
		panel = size.H
	}
	_, _, _, ba, err := config.ParseColor(cfg.Background)
	if err != nil {
		ba = 230
	}
	bg := core.RGBA(24, 26, 32, ba)
	if r, g, bl, _, e := config.ParseColor(cfg.Background); e == nil {
		bg = core.RGBA(r, g, bl, ba)
	}
	ar, ag, ab, _, err := config.ParseColor(cfg.Accent)
	if err != nil {
		ar, ag, ab = 88, 166, 255
	}
	accent := core.RGB(ar, ag, ab)

	b.Fill(core.Rect{X: 0, Y: 0, W: size.W, H: panel}, bg)
	if panel >= 2 {
		b.Fill(core.Rect{X: 0, Y: panel - 2, W: size.W, H: 2}, accent)
	}
	if panel >= 9 {
		drawText(b, 10, panel/2-3, "GONE-DESKTOP", core.Text, 1)
	}
	drawWorkspaces(b, size.W, panel, cfg.Workspaces, 0, accent, core.TextMuted)
	return b
}

// drawWorkspaces renders one small box per workspace at the panel's right
// edge. The active index is filled with the accent colour.
func drawWorkspaces(b *core.Buffer, width, panel, count, active int, accent, muted core.Color) {
	if count < 1 || panel < 12 {
		return
	}
	const box, gap = 10, 4
	total := count*box + (count-1)*gap
	x := width - total - 10
	if x < 0 {
		return
	}
	y := (panel - box) / 2
	for i := 0; i < count; i++ {
		r := core.Rect{X: x + i*(box+gap), Y: y, W: box, H: box}
		if i == active {
			b.Fill(r, accent)
		} else {
			b.Stroke(r, muted, 1)
		}
	}
}

// ---------------------------------------------------------------------------
// Minimal 3x5 bitmap font. Each row is a 3-bit mask, most significant bit is
// the leftmost pixel. This keeps the shell layer asset-free.
// ---------------------------------------------------------------------------

var font3x5 = map[rune][5]uint8{
	' ': {0, 0, 0, 0, 0},
	'-': {0, 0, 7, 0, 0},
	'.': {0, 0, 0, 0, 2},
	':': {0, 2, 0, 2, 0},
	'0': {7, 5, 5, 5, 7},
	'1': {2, 6, 2, 2, 7},
	'2': {7, 1, 7, 4, 7},
	'3': {7, 1, 7, 1, 7},
	'4': {5, 5, 7, 1, 1},
	'5': {7, 4, 7, 1, 7},
	'6': {7, 4, 7, 5, 7},
	'7': {7, 1, 2, 2, 2},
	'8': {7, 5, 7, 5, 7},
	'9': {7, 5, 7, 1, 7},
	'A': {2, 5, 7, 5, 5},
	'B': {6, 5, 6, 5, 6},
	'C': {7, 4, 4, 4, 7},
	'D': {6, 5, 5, 5, 6},
	'E': {7, 4, 6, 4, 7},
	'F': {7, 4, 6, 4, 4},
	'G': {7, 4, 5, 5, 7},
	'H': {5, 5, 7, 5, 5},
	'I': {7, 2, 2, 2, 7},
	'J': {1, 1, 1, 5, 7},
	'K': {5, 5, 6, 5, 5},
	'L': {4, 4, 4, 4, 7},
	'M': {5, 7, 7, 5, 5},
	'N': {5, 7, 7, 7, 5},
	'O': {2, 5, 5, 5, 2},
	'P': {6, 5, 6, 4, 4},
	'Q': {2, 5, 5, 7, 3},
	'R': {6, 5, 6, 5, 5},
	'S': {7, 4, 7, 1, 7},
	'T': {7, 2, 2, 2, 2},
	'U': {5, 5, 5, 5, 7},
	'V': {5, 5, 5, 5, 2},
	'W': {5, 5, 7, 7, 5},
	'X': {5, 5, 2, 5, 5},
	'Y': {5, 5, 2, 2, 2},
	'Z': {7, 1, 2, 4, 7},
}

func drawText(b *core.Buffer, x, y int, text string, c core.Color, scale int) {
	if scale < 1 {
		scale = 1
	}
	for _, ch := range strings.ToUpper(text) {
		g, ok := font3x5[ch]
		if !ok {
			x += 4 * scale
			continue
		}
		for row := 0; row < 5; row++ {
			for col := 0; col < 3; col++ {
				if g[row]&(1<<uint(2-col)) != 0 {
					b.Fill(core.Rect{X: x + col*scale, Y: y + row*scale, W: scale, H: scale}, c)
				}
			}
		}
		x += 4 * scale
	}
}

// ---------------------------------------------------------------------------
// Global shortcuts
// ---------------------------------------------------------------------------

// keysyms used by the default bindings (XKB convention).
const (
	keyReturn = 0xFF0D
	keyEscape = 0xFF1B
	keyLeft   = 0xFF51
	keyRight  = 0xFF54
	keyUp     = 0xFF52
	keyDown   = 0xFF53
	keyF4     = 0xFFBF
)

// parseBinding converts a "Mod+Key" string into core modifier bits and an
// XKB-style keysym. Letter keys are normalised to lower case so that
// "Super+Q" matches both the shifted and unshifted keysym.
func parseBinding(s string) (mods, key uint32, ok bool) {
	parts := strings.Split(s, "+")
	for i, part := range parts {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" {
			return 0, 0, false
		}
		if i == len(parts)-1 {
			key, ok = keySym(part)
			continue
		}
		switch part {
		case "super", "meta", "win", "logo":
			mods |= core.ModSuper
		case "ctrl", "control":
			mods |= core.ModControl
		case "alt":
			mods |= core.ModAlt
		case "shift":
			mods |= core.ModShift
		case "caps":
			mods |= core.ModCaps
		default:
			return 0, 0, false
		}
	}
	return mods, key, ok
}

func keySym(name string) (uint32, bool) {
	switch name {
	case "return", "enter":
		return keyReturn, true
	case "escape", "esc":
		return keyEscape, true
	case "left":
		return keyLeft, true
	case "right":
		return keyRight, true
	case "up":
		return keyUp, true
	case "down":
		return keyDown, true
	case "space":
		return ' ', true
	case "tab":
		return 0xFF09, true
	case "f1":
		return 0xFFBE, true
	case "f4":
		return keyF4, true
	}
	if len(name) >= 2 && name[0] == 'f' {
		if n, err := strconv.Atoi(name[1:]); err == nil && n >= 1 && n <= 12 {
			return 0xFFBD + uint32(n), true
		}
	}
	if len(name) == 1 {
		ch := name[0]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' {
			return uint32(ch), true
		}
	}
	return 0, false
}

func normaliseKey(key uint32) uint32 {
	if key >= 'A' && key <= 'Z' {
		return key + ('a' - 'A')
	}
	return key
}

// HandleEvent implements the session-level global shortcuts. It returns true
// when the event was consumed. It is exposed for the shell/input layer to
// call; the Session never reads core.Compositor.Events() itself because that
// channel is the compositor's single input stream and reading from it would
// steal events from clients.
func (s *Session) HandleEvent(e core.Event) bool {
	if e.Kind != core.EventKey || e.Key.State != core.KeyPressed {
		return false
	}
	actions := make([]string, 0, len(s.cfg.Keybindings))
	for action := range s.cfg.Keybindings {
		actions = append(actions, action)
	}
	sort.Strings(actions)
	for _, action := range actions {
		mods, key, ok := parseBinding(s.cfg.Keybindings[action])
		if !ok {
			continue
		}
		if e.Key.Mods&mods != mods || normaliseKey(e.Key.Key) != key {
			continue
		}
		return s.runAction(action)
	}
	return false
}

func (s *Session) runAction(action string) bool {
	// Only actions that touch the scene need the compositor; quit and spawn
	// work even before a compositor exists (useful in tests and embedders).
	coreComp := func() core.Compositor { return s.comp.Core() }
	switch {
	case action == "quit":
		s.requestQuit()
	case action == "close":
		if v := coreComp().Active(); v != nil {
			coreComp().CloseView(v)
		}
	case action == "terminal":
		s.spawn(s.cfg.Terminal)
	case action == "launcher":
		if s.cfg.Launcher != "" {
			s.spawn(s.cfg.Launcher)
		}
	case action == "workspace_next":
		c := coreComp()
		c.SetWorkspace((c.Workspace() + 1) % s.cfg.Workspaces)
		s.refreshShell()
	case action == "workspace_prev":
		c := coreComp()
		c.SetWorkspace((c.Workspace() - 1 + s.cfg.Workspaces) % s.cfg.Workspaces)
		s.refreshShell()
	case strings.HasPrefix(action, "workspace_"):
		n, err := strconv.Atoi(strings.TrimPrefix(action, "workspace_"))
		if err != nil || n < 1 || n > s.cfg.Workspaces {
			return false
		}
		coreComp().SetWorkspace(n - 1)
		s.refreshShell()
	default:
		return false
	}
	return true
}

// spawn starts a user-configured program and records it for teardown.
func (s *Session) spawn(line string) {
	argv := parseExec(line)
	if len(argv) == 0 {
		return
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = os.Environ()
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		logf("warn: spawn %q: %v", line, err)
		return
	}
	s.mu.Lock()
	s.appCmds = append(s.appCmds, cmd)
	s.mu.Unlock()
}

// refreshShell is retained for config-driven workspace shortcuts. The rich
// shell owns its own frame buffer and repaints on each compositor redraw, so
// no explicit push is needed here.
func (s *Session) refreshShell() {}

// bindingSummary is used by the CLI's --dump-shortcuts output.
func bindingSummary(cfg *config.Config) string {
	actions := make([]string, 0, len(cfg.Keybindings))
	for a := range cfg.Keybindings {
		actions = append(actions, a)
	}
	sort.Strings(actions)
	var b strings.Builder
	for _, a := range actions {
		fmt.Fprintf(&b, "%s = %s\n", a, cfg.Keybindings[a])
	}
	return b.String()
}
