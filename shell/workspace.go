package shell

import (
	"lumen/core"
)

// Workspaces is the workspace overview overlay. The compositor only exposes
// views on the visible workspace, so the shell caches a small window-title
// snapshot for each workspace as it becomes visible.
type Workspaces struct {
	sh    *Shell
	rect  core.Rect
	cells []core.Rect
}

// NewWorkspaces creates an overview overlay.
func NewWorkspaces(sh *Shell) *Workspaces { return &Workspaces{sh: sh} }

// Active reports true; visibility is controlled by the shell.
func (w *Workspaces) Active() bool { return true }

// Close is a no-op hook kept for symmetry.
func (w *Workspaces) Close() {}

// Draw renders the overview grid into b.
func (w *Workspaces) Draw(b *core.Buffer) {
	t := w.sh.theme
	screen := w.sh.screenRect()
	b.Fill(screen, t.Scrim)
	cur := w.sh.comp.Workspace()
	count := max(1, w.sh.cfg.Workspaces)

	cols := 2
	if count > 6 {
		cols = 3
	}
	rows := (count + cols - 1) / cols
	cellW := min(300, (screen.W-80)/cols-20)
	cellH := min(200, (screen.H-100)/rows-20)
	gridW := cols*cellW + (cols-1)*20
	gridH := rows*cellH + (rows-1)*20
	x0 := (screen.W - gridW) / 2
	y0 := (screen.H-gridH)/2 + t.PanelHeight/2
	w.rect = core.NewRect(x0-16, y0-40+w.sh.overlayOffset(), gridW+32, gridH+56)
	w.cells = w.cells[:0]
	drawText(b, x0, y0-28, "Workspaces  ·  click to switch", t.Text, 1, t)

	for i := 0; i < count; i++ {
		cx := x0 + (i%cols)*(cellW+20)
		cy := y0 + (i/cols)*(cellH+20)
		r := core.NewRect(cx, cy, cellW, cellH)
		fillRoundRect(b, r, t.Radius, t.SurfaceBG)
		border := t.Border
		if i == cur {
			border = t.Accent
		}
		b.Stroke(r, border, 2)

		// Miniature window previews.
		titles := w.sh.workspaceWindows[i]
		preview := r.Shrink(14)
		preview.Y += 20
		preview.H -= 20
		if len(titles) == 0 {
			drawTextCentered(b, preview, "Empty", t.TextMuted, 1, t)
		}
		for j, title := range titles {
			if j >= 4 {
				break
			}
			mini := core.NewRect(preview.X, preview.Y+j*26, preview.W, 22)
			fillRoundRect(b, mini, 3, t.SurfaceAlt)
			drawText(b, mini.X+6, mini.Y+4, ellipsize(title, mini.W-12, t), t.Text, 1, t)
		}
		drawText(b, r.X+12, r.Y+6, strconvItoa(i+1), t.TextMuted, 1, t)
		if i == cur {
			drawTextRight(b, r.Right()-12, r.Y+6, "active", t.Accent, 1, t)
		}
		w.cells = append(w.cells, r)
	}
}

// HandleEvent routes clicks and Escape in the overview.
func (w *Workspaces) HandleEvent(e core.Event) bool {
	if keyPress(e) && e.Key.Key == keyEscape {
		w.sh.closeOverlay()
		return true
	}
	if e.Kind == core.EventPointerButton && e.Pointer.State == core.KeyPressed {
		p := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		for i, r := range w.cells {
			if r.Contains(p) {
				w.sh.setWorkspace(i)
				w.sh.closeOverlay()
				return true
			}
		}
		if !w.rect.Contains(p) {
			w.sh.closeOverlay()
		}
	}
	return true
}

// Switcher is the Alt+Tab window list. It is populated when opened so the
// list stays stable while Alt is held down.
type Switcher struct {
	sh    *Shell
	views []*core.View
	sel   int
	rect  core.Rect
	rows  []core.Rect
}

// NewSwitcher creates an empty switcher.
func NewSwitcher(sh *Shell) *Switcher { return &Switcher{sh: sh} }

// Open snapshots the current workspace windows and selects the next one.
func (s *Switcher) Open() {
	s.views = s.sh.comp.Views()
	s.sel = 0
	if len(s.views) > 1 {
		s.sel = 1 // Alt+Tab conventionally starts on the previous window
	}
}

// Next advances the selection by one window.
func (s *Switcher) Next() {
	if len(s.views) == 0 {
		return
	}
	s.sel = (s.sel + 1) % len(s.views)
}

// Prev moves the selection back by one window.
func (s *Switcher) Prev() {
	if len(s.views) == 0 {
		return
	}
	s.sel = (s.sel - 1 + len(s.views)) % len(s.views)
}

// Commit activates the selected window and dismisses the switcher.
func (s *Switcher) Commit() {
	if s.sel >= 0 && s.sel < len(s.views) {
		s.sh.comp.Activate(s.views[s.sel])
	}
	s.sh.closeOverlay()
}

// Active reports true; visibility is controlled by the shell.
func (s *Switcher) Active() bool { return true }

// Close clears the snapshot.
func (s *Switcher) Close() { s.views = nil }

// Draw renders the centered window list into b.
func (s *Switcher) Draw(b *core.Buffer) {
	t := s.sh.theme
	screen := s.sh.screenRect()
	w := min(480, screen.W-80)
	rowH := t.RowHeight + 8
	h := 40 + rowH*min(len(s.views), 8) + 16
	if h < 80 {
		h = 80
	}
	s.rect = core.NewRect((screen.W-w)/2, (screen.H-h)/2+s.sh.overlayOffset(), w, h)
	fillRoundRect(b, s.rect, t.Radius+4, t.Scrim)
	strokeRoundRect(b, s.rect, t.Radius+4, 1, t.Border, t.SurfaceBG)
	drawText(b, s.rect.X+14, s.rect.Y+12, "Switch window", t.TextMuted, 1, t)
	s.rows = s.rows[:0]
	for i, v := range s.views {
		if i >= 8 {
			break
		}
		r := core.NewRect(s.rect.X+10, s.rect.Y+38+i*rowH, s.rect.W-20, rowH-4)
		if i == s.sel {
			b.Fill(r, t.SelectionBG)
		}
		title := v.Surface.Title()
		if title == "" {
			title = v.Surface.AppID()
		}
		fg := t.Text
		if i == s.sel {
			fg = t.SelectionText
		}
		drawIcon(b, r.X+6, r.Y+5, t.IconSize, iconApp, fg, t)
		drawText(b, r.X+28, r.Y+6, ellipsize(title, r.W-40, t), fg, 1, t)
		s.rows = append(s.rows, r)
	}
	if len(s.views) == 0 {
		drawTextCentered(b, s.rect.Shrink(40), "No windows", t.TextMuted, 1, t)
	}
}

// HandleEvent routes arrow keys, Enter, clicks and Alt release.
func (s *Switcher) HandleEvent(e core.Event) bool {
	if keyPress(e) {
		switch e.Key.Key {
		case keyEscape:
			s.sh.closeOverlay()
			return true
		case keyTab:
			s.Next()
			return true
		case keyRight, keyDown:
			s.Next()
			return true
		case keyLeft, keyUp:
			s.Prev()
			return true
		case keyReturn:
			s.Commit()
			return true
		}
	}
	if keyRelease(e) && isAltKey(e.Key) {
		s.Commit()
		return true
	}
	if e.Kind == core.EventPointerButton && e.Pointer.State == core.KeyPressed {
		p := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		for i, r := range s.rows {
			if r.Contains(p) {
				if i == s.sel {
					s.Commit()
				} else {
					s.sel = i
					s.sh.redraw()
				}
				return true
			}
		}
		if !s.rect.Contains(p) {
			s.sh.closeOverlay()
		}
	}
	return true
}
