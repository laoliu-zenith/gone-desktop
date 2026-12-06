package shell

import (
	"testing"
	"time"

	"lumen/core"
)

type fakeSurface struct{}

func (fakeSurface) ID() uint64                 { return 1 }
func (fakeSurface) Title() string              { return "Terminal" }
func (fakeSurface) AppID() string              { return "term" }
func (fakeSurface) Size() core.Size            { return core.Size{W: 200, H: 100} }
func (fakeSurface) Buffer() *core.Buffer       { return nil }
func (fakeSurface) Damage() []core.Rect        { return nil }
func (fakeSurface) AcceptsInput(x, y int) bool { return true }
func (fakeSurface) Role() string               { return "toplevel" }

type fakeCompositor struct{ ws int }

func (*fakeCompositor) Renderer() core.Renderer { return nil }
func (*fakeCompositor) Screen() core.Size       { return core.Size{W: 800, H: 600} }
func (c *fakeCompositor) Views() []*core.View {
	return []*core.View{{Surface: fakeSurface{}, X: 10, Y: 40, Workspace: c.ws}}
}
func (c *fakeCompositor) Active() *core.View { return c.Views()[0] }
func (*fakeCompositor) Activate(*core.View)  {}
func (*fakeCompositor) CloseView(*core.View) {}
func (c *fakeCompositor) SetWorkspace(i int) { c.ws = i }
func (c *fakeCompositor) Workspace() int     { return c.ws }
func (*fakeCompositor) Damage(core.Rect)     {}
func (*fakeCompositor) Quit()                {}

// TestMinimalDefaults locks in the quiet-by-default policy: optional UI
// elements are off until the user enables them in Appearance settings.
func TestMinimalDefaults(t *testing.T) {
	c := DefaultConfig()
	if c.ShowBattery || c.ShowNetwork || c.ShowVolume || c.ShowWindowTitle || c.ShowNotifications {
		t.Fatalf("optional chrome must be off by default: %+v", c)
	}
	if !c.Animations {
		t.Fatal("animations should be enabled by default")
	}
	if !c.RoundedCorners || c.CornerRadius != 12 {
		t.Fatalf("rounded corners should default to radius 12: %+v", c)
	}
	if got := DarkTheme().WithRadius(c.CornerRadius, c.RoundedCorners).Radius; got != 12 {
		t.Fatalf("theme radius = %d, want 12", got)
	}
	if got := DarkTheme().WithRadius(12, false).Radius; got != 0 {
		t.Fatalf("disabled rounded corners should give radius 0, got %d", got)
	}
}

// TestOverlayAnimation verifies the short slide-in runs and settles.
func TestOverlayAnimation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := New(&fakeCompositor{}, nil)
	s.startAnim()
	if !s.animating || s.overlayOffset() <= 0 {
		t.Fatal("opening an overlay should start a non-zero slide")
	}
	s.animStart = time.Now().Add(-time.Second)
	if !s.advanceAnim(time.Now()) || s.animating {
		t.Fatal("animation should finish after its duration")
	}
	if got := s.overlayOffset(); got != 0 {
		t.Fatalf("settled offset = %d, want 0", got)
	}
}

func TestSmoke(t *testing.T) {
	// Keep settings changes made by the test out of the real config.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	events := make(chan core.Event, 64)
	comp := &fakeCompositor{}
	s := New(comp, events)
	go s.Run()
	defer s.Stop()

	buf := s.Frame()
	if buf == nil || buf.Width != 800 || buf.Height != 600 {
		t.Fatalf("bad frame: %+v", buf)
	}

	send := func(kind core.EventKind, k core.KeyEvent, p core.PointerEvent) {
		events <- core.Event{Kind: kind, Key: k, Pointer: p}
		time.Sleep(2 * time.Millisecond)
	}
	key := func(code uint32, mods uint32, state core.KeyState, text string) {
		send(core.EventKey, core.KeyEvent{Key: code, Mods: mods, State: state, Text: text}, core.PointerEvent{})
	}
	ptr := func(x, y int, button uint32, state core.KeyState) {
		send(core.EventPointerButton, core.KeyEvent{}, core.PointerEvent{X: x, Y: y, Button: button, State: state})
	}

	// Launcher: open, search, navigate, launch attempt, close.
	key(keySuperL, core.ModSuper, core.KeyPressed, "")
	key('f', 0, core.KeyPressed, "f")
	key(keyDown, 0, core.KeyPressed, "")
	key(keyReturn, 0, core.KeyPressed, "")
	key(keyEscape, 0, core.KeyPressed, "")

	// Alt+Tab switcher with Alt release commit.
	key(keyTab, core.ModAlt, core.KeyPressed, "")
	key(keyTab, core.ModAlt, core.KeyPressed, "")
	key(keyAltL, core.ModAlt, core.KeyReleased, "")

	// Notification center and settings.
	key('n', core.ModSuper, core.KeyPressed, "")
	ptr(700, 100, 0, core.KeyPressed)
	key('s', core.ModSuper, core.KeyPressed, "")
	ptr(500, 200, 0, core.KeyPressed)
	key(keyEscape, 0, core.KeyPressed, "")

	// Workspace switch, overview, lock/unlock.
	key(keyRight, core.ModControl|core.ModAlt, core.KeyPressed, "")
	key(keyDelete, core.ModControl|core.ModAlt, core.KeyPressed, "")
	key(keyReturn, 0, core.KeyPressed, "")

	// Let the shell drain the queued input events (notably the notification
	// center close, which marks existing messages read) before posting.
	time.Sleep(50 * time.Millisecond)

	// Notification posted from another goroutine.
	s.notifications.Post("test", "summary", "body", 1)
	time.Sleep(20 * time.Millisecond)
	if got := s.notifications.UnreadCount(); got != 1 {
		t.Fatalf("expected one unread notification, got %d (overlay=%T locked=%v)", got, s.overlay, s.locked)
	}
}
