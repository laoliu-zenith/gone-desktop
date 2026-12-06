package shell

import (
	"os"
	"strconv"
	"strings"
	"time"

	"lumen/core"
)

// Panel is the always-visible top bar. It owns its hit regions so clicks can
// be routed without a separate global widget tree.
type Panel struct {
	sh *Shell

	rect         core.Rect
	gridBtn      core.Rect
	storeBtn     core.Rect
	workspaceBtn core.Rect
	bellBtn      core.Rect
	settingsBtn  core.Rect
	powerBtn     core.Rect
	netBtn       core.Rect
	batteryBtn   core.Rect
	volumeBtn    core.Rect

	hovered string
}

// NewPanel creates the top bar.
func NewPanel(sh *Shell) *Panel { return &Panel{sh: sh} }

// panelHeight returns the configured bar height with sane bounds.
func (p *Panel) height() int {
	h := p.sh.cfg.PanelHeight
	if h < 24 || h > 64 {
		h = 36
	}
	return h
}

// Draw paints the panel into b. It is a floating rounded bar inset from the
// screen edges; all hit regions are positioned relative to p.rect so clicks
// line up with what is drawn.
func (p *Panel) Draw(b *core.Buffer) {
	t := p.sh.theme
	screen := p.sh.screenRect()
	h := p.height()
	margin := 0
	if t.Radius > 0 {
		margin = 8
	}
	p.rect = core.NewRect(margin, margin, screen.W-2*margin, h)
	if p.rect.W <= 0 {
		return
	}
	strokeRoundRect(b, p.rect, t.Radius, 1, t.PanelBorder, t.PanelBG)

	// Left: application grid and workspace indicator.
	p.gridBtn = core.NewRect(p.rect.X+6, p.rect.Y+(h-24)/2, 24, 24)
	gridColor := t.PanelText
	if p.hovered == "grid" {
		gridColor = t.Accent
	}
	drawIcon(b, p.gridBtn.X+4, p.gridBtn.Y+4, 16, iconGrid, gridColor, t)

	p.storeBtn = core.NewRect(p.gridBtn.Right()+4, p.rect.Y+(h-24)/2, 24, 24)
	drawIcon(b, p.storeBtn.X+4, p.storeBtn.Y+4, 16, iconStore, p.iconColor("store", t.PanelText), t)

	p.workspaceBtn = core.NewRect(p.storeBtn.Right()+2, p.rect.Y+(h-24)/2, 56, 24)
	wsLabel := strconvItoa(p.sh.comp.Workspace()+1) + "/" + strconvItoa(max(1, p.sh.cfg.Workspaces))
	state := btnNormal
	if p.hovered == "workspace" {
		state = btnHover
	}
	drawButton(b, p.workspaceBtn, wsLabel, state, t)

	// Center: active window title (off by default for a quieter panel).
	if p.sh.cfg.ShowWindowTitle {
		if active := p.sh.comp.Active(); active != nil {
			title := active.Surface.Title()
			if title == "" {
				title = active.Surface.AppID()
			}
			center := core.NewRect(p.rect.X+p.rect.W/3, p.rect.Y, p.rect.W/3, h)
			drawTextCentered(b, center, ellipsize(title, center.W-10, t), t.PanelText, 1, t)
		}
	}

	// Right: clock, notification bell, settings and power. Tray indicators
	// are opt-in and hidden until enabled in Appearance settings.
	x := p.rect.Right() - 6
	iconY := p.rect.Y + (h-16)/2
	p.powerBtn = core.NewRect(x-24, p.rect.Y+(h-24)/2, 24, 24)
	drawIcon(b, p.powerBtn.X+4, iconY, 16, iconPower, p.iconColor("power", t.PanelText), t)
	x = p.powerBtn.X - 6

	p.settingsBtn = core.NewRect(x-24, p.rect.Y+(h-24)/2, 24, 24)
	drawIcon(b, p.settingsBtn.X+4, iconY, 16, iconSettings, p.iconColor("settings", t.PanelText), t)
	x = p.settingsBtn.X - 6

	p.bellBtn = core.NewRect(x-24, p.rect.Y+(h-24)/2, 24, 24)
	drawIcon(b, p.bellBtn.X+4, iconY, 16, iconBell, p.iconColor("bell", t.PanelText), t)
	if unread := p.sh.notifications.UnreadCount(); unread > 0 {
		b.Fill(core.NewRect(p.bellBtn.Right()-6, p.bellBtn.Y+2, 5, 5), t.Danger)
	}
	x = p.bellBtn.X - 10

	clock := p.sh.clockText()
	cw := textWidth(clock, 1, t)
	clockX := x - cw - 8
	drawText(b, clockX, p.rect.Y+(h-t.LineHeight)/2, clock, t.PanelText, 1, t)
	x = clockX - 10

	if p.sh.cfg.ShowVolume {
		p.volumeBtn = core.NewRect(x-22, p.rect.Y+(h-24)/2, 22, 24)
		drawIcon(b, p.volumeBtn.X+3, iconY, 16, iconVolume, p.iconColor("volume", t.PanelText), t)
		x = p.volumeBtn.X - 4
	}
	if p.sh.cfg.ShowBattery {
		p.batteryBtn = core.NewRect(x-26, p.rect.Y+(h-24)/2, 26, 24)
		batteryColor := p.iconColor("battery", t.PanelText)
		if pct, charging := batteryInfo(); !charging {
			if pct < 20 {
				batteryColor = t.Danger
			} else if pct < 50 {
				batteryColor = t.Warning
			}
		}
		drawIcon(b, p.batteryBtn.X+5, iconY, 16, iconBattery, batteryColor, t)
		x = p.batteryBtn.X - 4
	}
	if p.sh.cfg.ShowNetwork {
		p.netBtn = core.NewRect(x-22, p.rect.Y+(h-24)/2, 22, 24)
		netColor := t.PanelText
		if !networkOnline() {
			netColor = t.TextMuted
		}
		drawIcon(b, p.netBtn.X+3, iconY, 16, iconWifi, p.iconColor("network", netColor), t)
	}
}

// iconColor applies the hover highlight to a tray icon.
func (p *Panel) iconColor(id string, base core.Color) core.Color {
	if p.hovered == id {
		return p.sh.theme.Accent
	}
	return base
}

// clockText formats the current time according to the settings.
func (s *Shell) clockText() string {
	now := time.Now()
	layout := "15:04"
	if !s.cfg.Clock24 {
		layout = "3:04 PM"
	}
	if s.cfg.ShowSeconds {
		if s.cfg.Clock24 {
			layout = "15:04:05"
		} else {
			layout = "3:04:05 PM"
		}
	}
	return now.Format(layout)
}

// batteryInfo returns the charge percentage and whether the battery is
// charging. A missing battery is reported as 100% / not charging.
func batteryInfo() (int, bool) {
	for _, name := range []string{"BAT0", "BAT1"} {
		base := "/sys/class/power_supply/" + name + "/"
		data, err := os.ReadFile(base + "capacity")
		if err != nil {
			continue
		}
		pct, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			continue
		}
		status, _ := os.ReadFile(base + "status")
		return pct, strings.EqualFold(strings.TrimSpace(string(status)), "Charging")
	}
	return 100, false
}

// HandleEvent routes panel pointer events. It reports whether the event was
// consumed (i.e. the pointer was over the bar).
func (p *Panel) HandleEvent(e core.Event) bool {
	switch e.Kind {
	case core.EventPointerMotion:
		pt := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		hover := ""
		for id, r := range map[string]core.Rect{
			"grid": p.gridBtn, "store": p.storeBtn, "workspace": p.workspaceBtn, "bell": p.bellBtn,
			"settings": p.settingsBtn, "power": p.powerBtn, "network": p.netBtn,
			"battery": p.batteryBtn, "volume": p.volumeBtn,
		} {
			if r.Contains(pt) {
				hover = id
				break
			}
		}
		if hover != p.hovered {
			p.hovered = hover
			p.sh.redraw()
		}
		return p.rect.Contains(pt) || hover != ""
	case core.EventPointerButton:
		if e.Pointer.State != core.KeyPressed {
			return p.rect.Contains(core.Point{X: e.Pointer.X, Y: e.Pointer.Y})
		}
		pt := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		switch {
		case p.gridBtn.Contains(pt):
			p.sh.toggleLauncher()
		case p.storeBtn.Contains(pt):
			p.sh.toggleStore()
		case p.workspaceBtn.Contains(pt):
			p.sh.setWorkspace((p.sh.comp.Workspace() + 1) % max(1, p.sh.cfg.Workspaces))
		case p.bellBtn.Contains(pt):
			p.sh.toggleNotifications()
		case p.settingsBtn.Contains(pt):
			p.sh.toggleSettings()
		case p.powerBtn.Contains(pt):
			p.sh.showLock()
		case p.netBtn.Contains(pt):
			p.sh.toggleSettings()
			if s, ok := p.sh.overlay.(*Settings); ok {
				s.page = 3
			}
		case p.batteryBtn.Contains(pt):
			// Battery details are informational; a click opens settings.
			p.sh.toggleSettings()
		}
		return p.rect.Contains(pt)
	}
	return false
}
