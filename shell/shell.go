package shell

import (
	"sync"
	"time"

	"lumen/core"
)

// overlayLayer is implemented by every modal shell surface. The shell draws
// at most one overlay at a time, above the panel and the notification banners.
type overlayLayer interface {
	Draw(*core.Buffer)
	HandleEvent(core.Event) bool
	Active() bool
	Close()
}

// Shell is the desktop shell. It consumes input events on its own goroutine,
// maintains the overlay state and publishes a screen-sized RGBA buffer through
// Frame() for the compositor to draw above client windows.
type Shell struct {
	comp   core.Compositor
	events <-chan core.Event

	// mu guards the publish buffer, the theme/config and the overlay state.
	mu      sync.Mutex
	frame   *core.Buffer // stable pointer returned by Frame()
	scratch *core.Buffer // drawing target; copied into frame on each redraw

	cfg   Config
	theme Theme

	panel         *Panel
	launcher      *Launcher
	store         *Store
	notifications *NotificationCenter
	settings      *Settings
	workspaces    *Workspaces
	switcher      *Switcher
	overlay       overlayLayer
	locked        bool

	// workspaceWindows caches window titles for workspaces that are no
	// longer visible, so the overview can show more than the active one.
	workspaceWindows map[int][]string

	pointer core.Point

	// animStart/animating drive the short slide-in used when an overlay
	// opens. The redraw loop ticks fast only while an animation is active.
	animStart time.Time
	animating bool

	stop     chan struct{}
	done     chan struct{}
	wakeup   chan struct{}
	stopOnce sync.Once
	running  bool
}

// New constructs a shell bound to comp. The events channel carries input
// events from the compositor; a nil channel simply disables input.
func New(comp core.Compositor, events <-chan core.Event) *Shell {
	cfg := loadConfig()
	theme := ThemeByName(cfg.Theme).WithRadius(cfg.CornerRadius, cfg.RoundedCorners)
	if accent, ok := parseHexColor(cfg.Accent); ok {
		theme = theme.WithAccent(accent)
	}
	sz := comp.Screen()
	s := &Shell{
		comp:             comp,
		events:           events,
		cfg:              cfg,
		theme:            theme,
		frame:            core.NewBuffer(sz.W, sz.H, core.FormatARGB8888),
		scratch:          core.NewBuffer(sz.W, sz.H, core.FormatARGB8888),
		workspaceWindows: make(map[int][]string),
		stop:             make(chan struct{}),
		done:             make(chan struct{}),
		wakeup:           make(chan struct{}, 1),
	}
	s.panel = NewPanel(s)
	s.notifications = NewNotificationCenter(s)
	s.launcher = NewLauncher(s)
	s.store = NewStore(s)
	s.settings = NewSettings(s)
	s.workspaces = NewWorkspaces(s)
	s.switcher = NewSwitcher(s)
	return s
}

// Frame returns the current shell layer. The returned pointer is stable; the
// shell redraws its contents in place. Callers should re-register the layer
// only when the screen size changes.
func (s *Shell) Frame() *core.Buffer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame
}

// Run starts the shell event loop. It blocks until Stop is called or the
// process exits. Run is safe to call only once.
func (s *Shell) Run() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()

	s.notifications.Start()
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	lastSecond := -1
	s.redraw()

	events := s.events
	for {
		select {
		case <-s.stop:
			s.notifications.Stop()
			close(s.done)
			return
		case e, ok := <-events:
			if !ok {
				events = nil // a closed input stream must not spin
				continue
			}
			s.handleEvent(e)
		case <-ticker.C:
			now := time.Now()
			moving := s.advanceAnim(now)
			sec := now.Second()
			if moving || sec != lastSecond {
				lastSecond = sec
				s.notifications.Tick()
				s.redraw()
			}
		case <-s.wakeup:
			s.redraw()
		}
	}
}

// Stop asks the shell loop to exit and waits for it to finish. It is
// idempotent and safe to call before Run.
func (s *Shell) Stop() {
	s.stopOnce.Do(func() { close(s.stop) })
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if running {
		<-s.done
	}
}

// screenRect returns the output bounds as a core.Rect.
func (s *Shell) screenRect() core.Rect {
	sz := s.comp.Screen()
	return core.NewRect(0, 0, sz.W, sz.H)
}

// signalRedraw asks the Run goroutine to repaint. Safe from any goroutine.
func (s *Shell) signalRedraw() {
	select {
	case s.wakeup <- struct{}{}:
	default:
	}
}

// startAnim begins the short slide-in of a freshly opened overlay.
func (s *Shell) startAnim() {
	if !s.cfg.Animations {
		return
	}
	s.animStart = time.Now()
	s.animating = true
}

// advanceAnim reports whether a frame must be repainted. It is only called
// from the shell loop goroutine.
func (s *Shell) advanceAnim(now time.Time) bool {
	if !s.animating {
		return false
	}
	if now.Sub(s.animStart) >= 200*time.Millisecond {
		s.animating = false
	}
	return true
}

// overlayOffset is the remaining vertical slide distance for overlays.
func (s *Shell) overlayOffset() int {
	if !s.cfg.Animations || !s.animating {
		return 0
	}
	p := float64(time.Since(s.animStart)) / float64(200*time.Millisecond)
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	ease := 1 - (1-p)*(1-p)*(1-p)
	return int((1 - ease) * 28)
}

// redraw paints the whole shell layer and invalidates the output. It is
// called from the Run goroutine only.
func (s *Shell) redraw() {
	s.mu.Lock()
	sz := s.comp.Screen()
	if sz.W != s.frame.Width || sz.H != s.frame.Height {
		s.frame = core.NewBuffer(sz.W, sz.H, core.FormatARGB8888)
		s.scratch = core.NewBuffer(sz.W, sz.H, core.FormatARGB8888)
	}
	b := s.scratch
	b.Clear(core.Transparent)

	// Refresh the cached titles for the workspace that is currently visible.
	views := s.comp.Views()
	titles := make([]string, 0, len(views))
	for _, v := range views {
		title := v.Surface.Title()
		if title == "" {
			title = v.Surface.AppID()
		}
		titles = append(titles, title)
	}
	ws := s.comp.Workspace()
	s.workspaceWindows[ws] = titles

	s.panel.Draw(b)
	if s.locked {
		s.drawLock(b)
	} else {
		if s.cfg.ShowNotifications {
			s.notifications.DrawBanners(b)
		}
		if s.overlay != nil && s.overlay.Active() {
			s.overlay.Draw(b)
		}
	}
	// Publish with one linear copy; the compositor never sees a half-drawn
	// frame because scratch and frame are different buffers.
	copy(s.frame.Data, b.Data)
	s.mu.Unlock()
	s.comp.Damage(core.NewRect(0, 0, sz.W, sz.H))
}

// handleEvent routes one input event through shortcuts, the active overlay
// and finally the panel.
func (s *Shell) handleEvent(e core.Event) {
	if e.Kind == core.EventPointerMotion {
		s.pointer = core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
	}
	if keyPress(e) {
		if act := shortcut(e.Key); act != actionNone {
			s.perform(act)
			s.redraw()
			return
		}
	}

	if s.locked {
		s.handleLockEvent(e)
		s.redraw()
		return
	}
	if s.overlay != nil {
		s.overlay.HandleEvent(e)
		s.redraw()
		return
	}
	if s.panel.HandleEvent(e) {
		s.redraw()
		return
	}
	// Pointer motion outside the panel still needs a repaint when the hover
	// state was cleared by Panel.HandleEvent.
	if e.Kind == core.EventPointerMotion {
		s.redraw()
	}
}

// perform executes a global shortcut action.
func (s *Shell) perform(a action) {
	switch a {
	case actionLauncher:
		s.toggleLauncher()
	case actionStore:
		s.toggleOverlay(s.store)
	case actionNotifications:
		s.toggleNotifications()
	case actionSettings:
		s.toggleSettings()
	case actionOverview:
		s.toggleOverview()
	case actionWorkspaceNext:
		s.setWorkspace(s.comp.Workspace() + 1)
	case actionWorkspacePrev:
		s.setWorkspace(s.comp.Workspace() - 1)
	case actionLock:
		s.showLock()
	case actionClose:
		s.closeOverlay()
	case actionSwitcher:
		if s.overlay == s.switcher {
			s.switcher.Next()
		} else {
			s.closeOverlay()
			s.switcher.Open()
			s.overlay = s.switcher
			s.startAnim()
		}
	}
}

// closeOverlay dismisses the active overlay, if any.
func (s *Shell) closeOverlay() {
	if s.overlay != nil {
		s.overlay.Close()
		s.overlay = nil
	}
}

// toggleOverlay opens target, or closes it when it is already active.
func (s *Shell) toggleOverlay(target overlayLayer) {
	if s.overlay == target {
		s.closeOverlay()
		return
	}
	s.closeOverlay()
	s.overlay = target
	s.startAnim()
}

func (s *Shell) toggleLauncher()      { s.toggleOverlay(s.launcher) }
func (s *Shell) toggleStore()         { s.toggleOverlay(s.store) }
func (s *Shell) toggleNotifications() { s.toggleOverlay(s.notifications) }
func (s *Shell) toggleSettings()      { s.toggleOverlay(s.settings) }
func (s *Shell) toggleOverview()      { s.toggleOverlay(s.workspaces) }
func (s *Shell) showLock()            { s.closeOverlay(); s.locked = true }

// setWorkspace asks the compositor to switch workspaces and refreshes the
// cached title snapshot for the new one.
func (s *Shell) setWorkspace(index int) {
	count := max(1, s.cfg.Workspaces)
	index = ((index % count) + count) % count
	s.comp.SetWorkspace(index)
	views := s.comp.Views()
	titles := make([]string, 0, len(views))
	for _, v := range views {
		title := v.Surface.Title()
		if title == "" {
			title = v.Surface.AppID()
		}
		titles = append(titles, title)
	}
	s.workspaceWindows[index] = titles
}

// applyConfig stores a new configuration, updates the theme and persists it.
func (s *Shell) applyConfig(c Config) {
	s.cfg = c
	s.theme = ThemeByName(c.Theme).WithRadius(c.CornerRadius, c.RoundedCorners)
	if accent, ok := parseHexColor(c.Accent); ok {
		s.theme = s.theme.WithAccent(accent)
	}
	_ = c.Save()
	s.redraw()
}

// drawLock paints the lock screen. The shell intentionally uses a simple
// click/Enter-to-unlock interaction; no real authentication is performed.
func (s *Shell) drawLock(b *core.Buffer) {
	r := b.Rect()
	b.Fill(r, core.RGBA(12, 14, 20, 246))
	t := s.theme
	center := core.NewRect(r.W/2-200, r.H/2-90, 400, 180)
	fillRoundRect(b, center, t.Radius+4, t.SurfaceBG)
	strokeRoundRect(b, center, t.Radius+4, 1, t.Border, t.SurfaceBG)
	drawTextCentered(b, core.NewRect(center.X, center.Y+24, center.W, 32), s.clockText(), t.Text, 2, t)
	drawTextCentered(b, core.NewRect(center.X, center.Y+80, center.W, 24), "Locked", t.TextMuted, 1, t)
	btn := core.NewRect(center.X+130, center.Bottom()-48, 140, 30)
	drawButton(b, btn, "Unlock", btnNormal, t)
}

// handleLockEvent unlocks on any click or on Enter/Escape.
func (s *Shell) handleLockEvent(e core.Event) {
	if keyPress(e) {
		if e.Key.Key == keyReturn || e.Key.Key == keyEscape || e.Key.Key == keySuperL || e.Key.Key == keySuperR {
			s.locked = false
		}
		return
	}
	if e.Kind == core.EventPointerButton && e.Pointer.State == core.KeyPressed {
		s.locked = false
	}
}
