package shell

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"lumen/core"
)

// Config is the on-disk settings document. It is intentionally small and
// entirely JSON so users can edit it by hand.
type Config struct {
	Theme             string   `json:"theme"`
	Accent            string   `json:"accent"`
	Clock24           bool     `json:"clock24"`
	ShowSeconds       bool     `json:"show_seconds"`
	ShowBattery       bool     `json:"show_battery"`
	ShowNetwork       bool     `json:"show_network"`
	ShowVolume        bool     `json:"show_volume"`
	ShowWindowTitle   bool     `json:"show_window_title"`
	ShowNotifications bool     `json:"show_notifications"`
	RoundedCorners    bool     `json:"rounded_corners"`
	CornerRadius      int      `json:"corner_radius"`
	PanelHeight       int      `json:"panel_height"`
	TapToClick        bool     `json:"tap_to_click"`
	NaturalScroll     bool     `json:"natural_scroll"`
	Animations        bool     `json:"animations"`
	Workspaces        int      `json:"workspaces"`
	KnownNetworks     []string `json:"known_networks"`
	ConnectedNetwork  string   `json:"connected_network"`
}

// DefaultConfig returns the settings used on a fresh installation.
func DefaultConfig() Config {
	return Config{
		Theme:             "dark",
		Accent:            "#58a6ff",
		Clock24:           true,
		ShowSeconds:       false,
		ShowBattery:       false,
		ShowNetwork:       false,
		ShowVolume:        false,
		ShowWindowTitle:   false,
		ShowNotifications: false,
		RoundedCorners:    true,
		CornerRadius:      12,
		PanelHeight:       36,
		TapToClick:        true,
		NaturalScroll:     false,
		Animations:        true,
		Workspaces:        4,
		KnownNetworks:     []string{"Home", "Office", "Guest"},
	}
}

// configPath resolves the settings file location following the XDG base
// directory specification, with a ~/.config fallback.
func configPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(home, ".config")
		} else {
			base = "/tmp"
		}
	}
	return filepath.Join(base, "gone-desktop", "settings.json")
}

// loadConfig reads the settings file, merging missing fields with defaults.
func loadConfig() Config {
	c := DefaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		return c
	}
	// Decode over the defaults so newly added fields keep their default.
	_ = json.Unmarshal(data, &c)
	if c.PanelHeight < 24 || c.PanelHeight > 64 {
		c.PanelHeight = DefaultConfig().PanelHeight
	}
	if c.Workspaces < 1 || c.Workspaces > 12 {
		c.Workspaces = DefaultConfig().Workspaces
	}
	if c.CornerRadius < 0 || c.CornerRadius > 32 {
		c.CornerRadius = DefaultConfig().CornerRadius
	}
	return c
}

// Save writes the settings atomically via a temporary file and rename.
func (c Config) Save() error {
	path := configPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// parseHexColor accepts #rgb, #rrggbb and plain rrggbb.
func parseHexColor(s string) (core.Color, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return core.Color{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return core.Color{}, false
	}
	return core.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), true
}

// networkOnline reports whether the kernel routing table has a default route.
func networkOnline() bool {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] != "Iface" && fields[1] == "00000000" {
			return true
		}
	}
	return false
}

// settingsRow is a clickable row produced during Draw and consumed by
// HandleEvent. Keeping hit regions beside their draw code avoids drift.
type settingsRow struct {
	rect  core.Rect
	label string
	value string
	kind  string // "toggle", "cycle", "action", "page"
	click func()
}

// Settings is the settings window overlay.
type Settings struct {
	sh     *Shell
	page   int
	rect   core.Rect
	rows   []settingsRow
	scroll int
}

var settingsPages = []string{"Display", "Appearance", "Input", "Network", "About"}

// NewSettings creates a settings overlay bound to sh.
func NewSettings(sh *Shell) *Settings { return &Settings{sh: sh} }

// Active always reports true; the shell controls visibility.
func (s *Settings) Active() bool { return true }

// Close is a no-op hook kept for symmetry with the other overlays.
func (s *Settings) Close() {}

// Draw renders the settings window into b.
func (s *Settings) Draw(b *core.Buffer) {
	t := s.sh.theme
	screen := s.sh.screenRect()
	w := min(680, screen.W-80)
	h := min(520, screen.H-80)
	s.rect = core.NewRect((screen.W-w)/2, (screen.H-h)/2+s.sh.overlayOffset(), w, h)
	fillRoundRect(b, s.rect, t.Radius+4, t.Scrim)
	strokeRoundRect(b, s.rect, t.Radius+4, 1, t.Border, t.SurfaceBG)
	s.rows = s.rows[:0]

	// Title bar.
	title := s.rect.Shrink(1)
	fillRoundRectTop(b, core.NewRect(title.X, title.Y, title.W, 44), t.Radius+3, t.SurfaceAlt)
	drawText(b, title.X+t.Pad, title.Y+14, "Settings", t.Text, 1, t)
	closeR := core.NewRect(title.Right()-36, title.Y+10, 26, 24)
	drawButton(b, closeR, "×", btnNormal, t)
	s.rows = append(s.rows, settingsRow{rect: closeR, kind: "action", click: s.sh.closeOverlay})

	// Sidebar with page tabs.
	sideW := 150
	sidebar := core.NewRect(s.rect.X+1, s.rect.Y+45, sideW, s.rect.H-46)
	fillRoundRectBottom(b, sidebar, t.Radius+3, t.SurfaceAlt)
	for i, name := range settingsPages {
		r := core.NewRect(sidebar.X+4, sidebar.Y+6+i*36, sidebar.W-8, 32)
		state := btnNormal
		if i == s.page {
			state = btnPressed
		}
		drawButton(b, r, name, state, t)
		page := i
		s.rows = append(s.rows, settingsRow{rect: r, kind: "page", click: func() { s.page = page }})
	}

	// Content area.
	content := core.NewRect(s.rect.X+sideW+1, s.rect.Y+45, s.rect.W-sideW-1, s.rect.H-46)
	y := content.Y + 16
	switch s.page {
	case 0: // Display
		sz := s.sh.comp.Screen()
		s.infoRow(b, content, &y, "Resolution", strconv.Itoa(sz.W)+" × "+strconv.Itoa(sz.H))
		backend := "unknown"
		if r := s.sh.comp.Renderer(); r != nil {
			backend = r.Name()
		}
		s.infoRow(b, content, &y, "Backend", backend)
		s.cycleRow(b, content, &y, "Workspaces", strconv.Itoa(s.sh.cfg.Workspaces), func() {
			c := s.sh.cfg
			c.Workspaces = c.Workspaces%8 + 1
			s.sh.applyConfig(c)
		})
	case 1: // Appearance
		s.infoRow(b, content, &y, "Theme", s.sh.cfg.Theme)
		s.cycleRow(b, content, &y, "Theme", s.sh.cfg.Theme, func() {
			c := s.sh.cfg
			if c.Theme == "dark" {
				c.Theme = "light"
			} else {
				c.Theme = "dark"
			}
			s.sh.applyConfig(c)
		})
		s.cycleRow(b, content, &y, "Accent", s.sh.cfg.Accent, func() {
			c := s.sh.cfg
			switch c.Accent {
			case "#58a6ff":
				c.Accent = "#56cc8e"
			case "#56cc8e":
				c.Accent = "#f5b74d"
			case "#f5b74d":
				c.Accent = "#ec5f67"
			default:
				c.Accent = "#58a6ff"
			}
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Rounded corners", s.sh.cfg.RoundedCorners, func() {
			c := s.sh.cfg
			c.RoundedCorners = !c.RoundedCorners
			s.sh.applyConfig(c)
		})
		s.cycleRow(b, content, &y, "Corner radius", strconv.Itoa(s.sh.cfg.CornerRadius), func() {
			c := s.sh.cfg
			switch c.CornerRadius {
			case 0:
				c.CornerRadius = 6
			case 6:
				c.CornerRadius = 12
			case 12:
				c.CornerRadius = 18
			case 18:
				c.CornerRadius = 24
			default:
				c.CornerRadius = 0
			}
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Window title", s.sh.cfg.ShowWindowTitle, func() {
			c := s.sh.cfg
			c.ShowWindowTitle = !c.ShowWindowTitle
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Notification banners", s.sh.cfg.ShowNotifications, func() {
			c := s.sh.cfg
			c.ShowNotifications = !c.ShowNotifications
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Network icon", s.sh.cfg.ShowNetwork, func() {
			c := s.sh.cfg
			c.ShowNetwork = !c.ShowNetwork
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Battery icon", s.sh.cfg.ShowBattery, func() {
			c := s.sh.cfg
			c.ShowBattery = !c.ShowBattery
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Volume icon", s.sh.cfg.ShowVolume, func() {
			c := s.sh.cfg
			c.ShowVolume = !c.ShowVolume
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Animations", s.sh.cfg.Animations, func() {
			c := s.sh.cfg
			c.Animations = !c.Animations
			s.sh.applyConfig(c)
		})
	case 2: // Input
		s.toggleRow(b, content, &y, "Tap to click", s.sh.cfg.TapToClick, func() {
			c := s.sh.cfg
			c.TapToClick = !c.TapToClick
			s.sh.applyConfig(c)
		})
		s.toggleRow(b, content, &y, "Natural scrolling", s.sh.cfg.NaturalScroll, func() {
			c := s.sh.cfg
			c.NaturalScroll = !c.NaturalScroll
			s.sh.applyConfig(c)
		})
	case 3: // Network
		status := "Offline"
		if networkOnline() {
			status = "Connected"
		}
		s.infoRow(b, content, &y, "Status", status)
		s.infoRow(b, content, &y, "Active", s.sh.cfg.ConnectedNetwork)
		for _, nw := range s.sh.cfg.KnownNetworks {
			net := nw
			label := "Connect"
			if net == s.sh.cfg.ConnectedNetwork {
				label = "Connected"
			}
			s.actionRow(b, content, &y, net, label, func() {
				c := s.sh.cfg
				if c.ConnectedNetwork == net {
					c.ConnectedNetwork = ""
				} else {
					c.ConnectedNetwork = net
				}
				s.sh.applyConfig(c)
			})
		}
	case 4: // About
		s.infoRow(b, content, &y, "Desktop", "gone-desktop shell")
		s.infoRow(b, content, &y, "Compositor", "lumen / Wayland")
		s.infoRow(b, content, &y, "Version", "0.1.2.3")
		s.infoRow(b, content, &y, "Runtime", "pure Go, no cgo")
	}
	drawText(b, content.X+t.Pad, content.Bottom()-22, "Changes are saved automatically", t.TextMuted, 1, t)
}

// infoRow draws a read-only label/value pair.
func (s *Settings) infoRow(b *core.Buffer, area core.Rect, y *int, label, value string) {
	t := s.sh.theme
	drawText(b, area.X+t.Pad, *y+8, label, t.Text, 1, t)
	drawTextRight(b, area.Right()-t.Pad, *y+8, value, t.TextMuted, 1, t)
	*y += s.sh.theme.RowHeight
}

// toggleRow draws a clickable boolean row.
func (s *Settings) toggleRow(b *core.Buffer, area core.Rect, y *int, label string, value bool, click func()) {
	t := s.sh.theme
	r := core.NewRect(area.X+t.Pad, *y, area.W-2*t.Pad, s.sh.theme.RowHeight-2)
	drawButton(b, r, "", btnNormal, t)
	drawText(b, r.X+t.Pad, r.Y+8, label, t.Text, 1, t)
	box := core.NewRect(r.Right()-24, r.Y+7, 14, 14)
	drawCheck(b, box, value, t)
	s.rows = append(s.rows, settingsRow{rect: r, label: label, kind: "toggle", click: click})
	*y += s.sh.theme.RowHeight
}

// cycleRow draws a row whose value can be cycled by clicking.
func (s *Settings) cycleRow(b *core.Buffer, area core.Rect, y *int, label, value string, click func()) {
	t := s.sh.theme
	r := core.NewRect(area.X+t.Pad, *y, area.W-2*t.Pad, s.sh.theme.RowHeight-2)
	drawButton(b, r, "", btnNormal, t)
	drawText(b, r.X+t.Pad, r.Y+8, label, t.Text, 1, t)
	drawTextRight(b, r.Right()-t.Pad, r.Y+8, value, t.Accent, 1, t)
	s.rows = append(s.rows, settingsRow{rect: r, label: label, kind: "cycle", click: click})
	*y += s.sh.theme.RowHeight
}

// actionRow draws a row with a button on the right.
func (s *Settings) actionRow(b *core.Buffer, area core.Rect, y *int, label, value string, click func()) {
	t := s.sh.theme
	r := core.NewRect(area.X+t.Pad, *y, area.W-2*t.Pad, s.sh.theme.RowHeight-2)
	drawButton(b, r, "", btnNormal, t)
	drawText(b, r.X+t.Pad, r.Y+8, label, t.Text, 1, t)
	btn := core.NewRect(r.Right()-84, r.Y+4, 76, r.H-8)
	drawButton(b, btn, value, btnNormal, t)
	s.rows = append(s.rows, settingsRow{rect: btn, label: label, kind: "action", click: click})
	*y += s.sh.theme.RowHeight
}

// HandleEvent routes pointer clicks and Escape to the settings rows.
func (s *Settings) HandleEvent(e core.Event) bool {
	if keyPress(e) && e.Key.Key == keyEscape {
		s.sh.closeOverlay()
		return true
	}
	if e.Kind != core.EventPointerButton || e.Pointer.State != core.KeyPressed {
		return true
	}
	p := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
	if !s.rect.Contains(p) {
		s.sh.closeOverlay()
		return true
	}
	for _, row := range s.rows {
		if row.rect.Contains(p) && row.click != nil {
			row.click()
			s.sh.redraw()
			return true
		}
	}
	return true
}
