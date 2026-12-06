package shell

import (
	"os/exec"
	"strings"
	"sync"
	"unicode"

	"lumen/core"
)

// Store is the application marketplace overlay. It lists packages from the
// catalog and hands installation to the `toge` package tool.
type Store struct {
	sh *Shell

	rect      core.Rect
	apps      []AppInfo
	query     string
	selection int
	scroll    int
	rows      []core.Rect
	buttons   []core.Rect
	closeBtn  core.Rect
	hover     string

	mu         sync.Mutex
	status     string
	installing map[string]bool
}

// NewStore loads the catalog and prepares the store overlay.
func NewStore(sh *Shell) *Store {
	return &Store{
		sh:         sh,
		apps:       loadCatalog(),
		installing: make(map[string]bool),
		status:     "Select an app and press Enter to install",
	}
}

func (s *Store) Active() bool { return true }
func (s *Store) Close()       {}

// visible returns the catalog entries matching the current search.
func (s *Store) visible() []AppInfo { return filterCatalog(s.apps, s.query) }

// Draw paints the store window and records hit regions for the next input.
func (s *Store) Draw(b *core.Buffer) {
	t := s.sh.theme
	screen := s.sh.screenRect()
	w := min(700, screen.W-80)
	h := min(540, screen.H-80)
	s.rect = core.NewRect((screen.W-w)/2, (screen.H-h)/2+s.sh.overlayOffset(), w, h)
	fillRoundRect(b, s.rect, t.Radius+4, t.Scrim)
	strokeRoundRect(b, s.rect, t.Radius+4, 1, t.Border, t.SurfaceBG)

	title := s.rect.Shrink(1)
	fillRoundRectTop(b, core.NewRect(title.X, title.Y, title.W, 44), t.Radius+3, t.SurfaceAlt)
	drawText(b, title.X+t.Pad, title.Y+14, "App Store", t.Text, 1, t)
	s.closeBtn = core.NewRect(title.Right()-36, title.Y+10, 26, 24)
	drawButton(b, s.closeBtn, "×", btnNormal, t)

	field := core.NewRect(s.rect.X+12, s.rect.Y+56, s.rect.W-24, 40)
	drawTextField(b, field, s.query, "Search applications…", true, t)

	list := core.NewRect(s.rect.X+12, field.Bottom()+8, s.rect.W-24, s.rect.Bottom()-field.Bottom()-72)
	b.Fill(list, t.SurfaceBG)
	s.rows, s.buttons = s.rows[:0], s.buttons[:0]

	apps := s.visible()
	rowH := t.RowHeight + 16
	capacity := list.H / rowH
	if s.scroll >= len(apps)-capacity && len(apps) > 0 {
		s.scroll = max(0, len(apps)-capacity)
	}
	if s.selection < s.scroll {
		s.scroll = s.selection
	}
	if s.selection >= s.scroll+capacity {
		s.scroll = s.selection - capacity + 1
	}

	for i := s.scroll; i < len(apps) && i < s.scroll+capacity; i++ {
		a := apps[i]
		r := core.NewRect(list.X+2, list.Y+(i-s.scroll)*rowH, list.W-4, rowH)
		if i == s.selection {
			b.Fill(r, t.SelectionBG)
		}
		drawAppIcon(b, r.X+6, r.Y+8, t.IconSize, a.Package, t)
		fg := t.Text
		if i == s.selection {
			fg = t.SelectionText
		}
		drawText(b, r.X+30, r.Y+6, ellipsize(a.Name, r.W/3, t), fg, 1, t)
		drawText(b, r.X+30, r.Y+23, ellipsize(a.Description, r.W-220, t), t.TextMuted, 1, t)
		drawTextRight(b, r.Right()-100, r.Y+6, a.Category, t.TextMuted, 1, t)

		btn := core.NewRect(r.Right()-88, r.Y+7, 76, rowH-14)
		s.mu.Lock()
		busy := s.installing[a.Package]
		s.mu.Unlock()
		label := "Install"
		state := btnNormal
		if s.hover == a.Package {
			state = btnHover
		}
		if busy {
			label = "…"
			state = btnDisabled
		}
		drawButton(b, btn, label, state, t)
		s.rows = append(s.rows, r)
		s.buttons = append(s.buttons, btn)
	}
	if len(apps) == 0 {
		drawTextCentered(b, list, "No matching applications", t.TextMuted, 1, t)
	}

	s.mu.Lock()
	status := s.status
	s.mu.Unlock()
	drawText(b, s.rect.X+t.Pad, s.rect.Bottom()-42, ellipsize(status, s.rect.W-2*t.Pad, t), t.TextMuted, 1, t)
	drawDivider(b, s.rect.X+12, s.rect.Bottom()-46, s.rect.W-24, t.Border)
	drawText(b, s.rect.X+t.Pad, s.rect.Bottom()-22, "Up/Down select   Enter install   Esc close", t.TextMuted, 1, t)
	drawTextRight(b, s.rect.Right()-t.Pad, s.rect.Bottom()-22, itoa(len(apps))+" apps", t.TextMuted, 1, t)
}

// HandleEvent routes keyboard and pointer input through the store.
func (s *Store) HandleEvent(e core.Event) bool {
	switch e.Kind {
	case core.EventKey:
		if e.Key.State != core.KeyPressed {
			return true
		}
		switch {
		case e.Key.Key == keyUp:
			s.selection = max(0, s.selection-1)
		case e.Key.Key == keyDown:
			s.selection = min(max(0, len(s.visible())-1), s.selection+1)
		case e.Key.Key == keyReturn:
			if apps := s.visible(); s.selection < len(apps) {
				s.install(apps[s.selection])
			}
		case e.Key.Key == keyBackspace:
			s.query = trimLastRune(s.query)
			s.selection = 0
		default:
			if r := e.Key.Key; r >= ' ' && r <= 0x10FFFF && unicode.IsPrint(rune(r)) {
				s.query += string(rune(r))
				s.selection = 0
			}
		}
		s.sh.signalRedraw()
		return true
	case core.EventPointerMotion:
		pt := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		s.hover = ""
		visible := s.visible()
		for i, btn := range s.buttons {
			if btn.Contains(pt) && i+s.scroll < len(visible) {
				s.hover = visible[i+s.scroll].Package
				break
			}
		}
		s.sh.signalRedraw()
		return s.rect.Contains(pt)
	case core.EventPointerButton:
		if e.Pointer.State != core.KeyPressed {
			return s.rect.Contains(core.Point{X: e.Pointer.X, Y: e.Pointer.Y})
		}
		pt := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		if s.closeBtn.Contains(pt) {
			s.sh.closeOverlay()
			return true
		}
		for i, btn := range s.buttons {
			if btn.Contains(pt) {
				if apps := s.visible(); i+s.scroll < len(apps) {
					s.selection = i + s.scroll
					s.install(apps[s.selection])
				}
				return true
			}
		}
		for i, r := range s.rows {
			if r.Contains(pt) {
				s.selection = i + s.scroll
				s.sh.signalRedraw()
				return true
			}
		}
		return s.rect.Contains(pt)
	}
	return false
}

// install runs toge in the background. A nil Stdin gives toge EOF, which it
// treats as an automatic yes, so the GUI never blocks on a prompt.
func (s *Store) install(app AppInfo) {
	s.mu.Lock()
	if s.installing[app.Package] {
		s.mu.Unlock()
		return
	}
	s.installing[app.Package] = true
	s.status = "Installing " + app.Name + "…"
	s.mu.Unlock()
	s.sh.signalRedraw()

	go func() {
		out, err := exec.Command("toge", "install", app.Package).CombinedOutput()
		ok := err == nil
		detail := strings.TrimSpace(string(out))
		if len(detail) > 120 {
			detail = detail[:120] + "…"
		}
		status := "Installed " + app.Name
		if !ok {
			status = "Failed to install " + app.Name
			if detail != "" {
				status += ": " + detail
			}
		}
		s.mu.Lock()
		delete(s.installing, app.Package)
		s.status = status
		s.mu.Unlock()
		s.sh.notifications.Post("App Store", app.Name, status, 1)
		s.sh.signalRedraw()
	}()
}

func trimLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[:len(r)-1])
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
