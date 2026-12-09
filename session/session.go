// Package session wires the lumen compositor into a usable desktop: it
// prepares the Wayland environment, takes over a virtual terminal, installs
// the shell layer, spawns autostart applications and owns the process
// lifecycle (signal handling and clean teardown).
package session

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gone-desktop/config"
	"gone-desktop/shell"
	"lumen"
	"lumen/core"
)

// Session is one running desktop session. Create it with New, then call Run;
// Run blocks until a SIGINT/SIGTERM, the compositor exits, or Close is called.
type Session struct {
	cfg    *config.Config
	comp   *lumen.Compositor
	vt     *VT
	shell  *shell.Shell
	events <-chan core.Event

	appCmds []*exec.Cmd

	sigCh     chan os.Signal
	quitCh    chan struct{}
	quitOnce  sync.Once
	closeOnce sync.Once

	mu      sync.Mutex
	running atomic.Bool
}

// New prepares the environment and constructs a compositor, but does not
// start it. A nil cfg selects config.Default().
func New(cfg *config.Config) (*Session, error) {
	if cfg == nil {
		cfg = config.Default()
	}
	cfg = cfg.Clone()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("session: invalid config: %w", err)
	}
	if err := prepareEnvironment(cfg); err != nil {
		return nil, err
	}

	s := &Session{
		cfg:    cfg,
		sigCh:  make(chan os.Signal, 4),
		quitCh: make(chan struct{}),
	}

	// A VT is optional: it is unavailable in nested sessions, containers and
	// headless test environments, so a failure here is only a warning.
	if !cfg.Headless && cfg.VT != "" && !strings.EqualFold(cfg.VT, "off") {
		vt, err := OpenVT(cfg.VT)
		if err != nil {
			logf("warn: %v (continuing without VT hand-over)", err)
		} else {
			s.vt = vt
		}
	}

	comp, err := lumen.New(lumen.Options{
		PreferGPU: cfg.PreferGPU,
		Socket:    cfg.Socket,
		Headless:  cfg.Headless,
	})
	if err != nil {
		if s.vt != nil {
			_ = s.vt.Close()
		}
		return nil, fmt.Errorf("session: compositor: %w", err)
	}
	s.comp = comp

	// The rich desktop shell is the single shell layer: panel, launcher,
	// notification centre, settings and workspace overview are all drawn
	// into its frame buffer, which the compositor composites above clients.
	s.shell = shell.New(comp.Core(), comp.Events())
	comp.Server().SetShellLayer(s.shell.Frame())
	// A separate subscription lets the session handle config-driven global
	// shortcuts without stealing events from the compositor or the shell.
	s.events = comp.Events()
	return s, nil
}

// Config returns a copy of the configuration in use.
func (s *Session) Config() *config.Config { return s.cfg.Clone() }

// Compositor exposes the underlying lumen compositor for embedders.
func (s *Session) Compositor() *lumen.Compositor { return s.comp }

// Run starts the compositor, autostarts applications and blocks until the
// session is asked to stop. It then tears everything down and returns.
func (s *Session) Run() error {
	if s == nil || s.comp == nil {
		return errors.New("session: nil Session (use New)")
	}
	if !s.running.CompareAndSwap(false, true) {
		return errors.New("session: already running")
	}
	defer s.running.Store(false)

	signal.Notify(s.sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(s.sigCh)

	if s.vt != nil {
		if err := s.vt.Activate(); err != nil {
			logf("warn: %v", err)
		}
	}

	r := s.comp.Renderer()
	backend := r.Name()
	if r.GPU() {
		backend += " (GPU)"
	} else {
		backend += " (CPU)"
	}
	logf("session started: backend=%s output=%dx%d wayland=%s",
		backend, r.Screen().W, r.Screen().H, os.Getenv("WAYLAND_DISPLAY"))
	for _, dev := range s.comp.InputDevices() {
		logf("input: %s (%s)", dev[0], dev[1])
	}

	compDone := make(chan error, 1)
	go func() { compDone <- s.comp.Start() }()
	// Autostarted clients connect immediately; give the server time to bind
	// its Wayland socket before spawning them.
	if !waitForWaylandSocket(2 * time.Second) {
		logf("warn: Wayland socket %s did not appear; autostart clients may fail", os.Getenv("WAYLAND_DISPLAY"))
	}
	if s.cfg.Autostart {
		s.appCmds = StartAutostart(ScanAutostart())
	}
	go s.shell.Run()
	go func() {
		for e := range s.events {
			s.HandleEvent(e)
		}
	}()

	var runErr error
	select {
	case sig := <-s.sigCh:
		logf("received %s, shutting down", sig)
	case <-s.quitCh:
		logf("shutdown requested")
	case err := <-compDone:
		if err != nil {
			runErr = fmt.Errorf("session: compositor: %w", err)
		}
	}

	// Quit closes the Wayland server, which unblocks the render loop.
	s.comp.Core().Quit()
	select {
	case err := <-compDone:
		if runErr == nil && err != nil {
			runErr = fmt.Errorf("session: compositor: %w", err)
		}
	case <-time.After(3 * time.Second):
		logf("warn: compositor did not stop within 3s")
	}

	s.teardown()
	logf("session stopped")
	return runErr
}

// Close asks a running session to shut down. It is safe to call repeatedly
// and from any goroutine; Run performs the actual teardown.
func (s *Session) Close() error {
	if s != nil {
		s.requestQuit()
	}
	return nil
}

// requestQuit signals the Run loop exactly once.
func (s *Session) requestQuit() {
	s.quitOnce.Do(func() { close(s.quitCh) })
}

// teardown releases resources in reverse construction order.
func (s *Session) teardown() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		cmds := s.appCmds
		s.appCmds = nil
		s.mu.Unlock()
		StopAutostart(cmds)
		if s.shell != nil {
			s.shell.Stop()
		}
		if s.vt != nil {
			if err := s.vt.Close(); err != nil {
				logf("warn: close VT: %v", err)
			}
		}
		if s.comp != nil {
			if err := s.comp.Close(); err != nil {
				logf("warn: close compositor: %v", err)
			}
		}
	})
}

// logf writes a diagnostic line to stderr. Keeping logging in one place
// makes it easy to redirect it to the shell layer later.
func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "gone-desktop: "+format+"\n", args...)
}
