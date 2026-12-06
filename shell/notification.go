package shell

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"lumen/core"
)

// Notification is one message in the inbox.
type Notification struct {
	ID      uint64
	App     string
	Summary string
	Body    string
	Urgency uint8 // 0 low, 1 normal, 2 critical
	Time    time.Time
	Read    bool
}

// notifyMessage is the JSON wire format accepted on the notification socket.
type notifyMessage struct {
	App     string `json:"app"`
	Summary string `json:"summary"`
	Body    string `json:"body"`
	Urgency uint8  `json:"urgency"`
}

type banner struct {
	n       Notification
	expires time.Time
}

// NotificationCenter owns the inbox, the Unix socket inbox and the notification
// center overlay. All mutable state is protected by mu because the socket
// reader goroutine posts into it while the shell goroutine draws it.
type NotificationCenter struct {
	sh *Shell

	mu         sync.Mutex
	items      []Notification
	banners    []banner
	nextID     uint64
	listener   net.Listener
	socketPath string
	stopped    bool

	rect     core.Rect
	rows     []core.Rect
	clearBtn core.Rect
}

// NewNotificationCenter creates an empty inbox.
func NewNotificationCenter(sh *Shell) *NotificationCenter {
	return &NotificationCenter{sh: sh}
}

// socketLocation returns the path used for the notification socket.
func socketLocation() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return filepath.Join(dir, "lumen-notify.sock")
		}
	}
	return fmt.Sprintf("/tmp/lumen-notify-%d.sock", os.Getuid())
}

// Start begins listening for notifications on a Unix socket. Failures are
// non-fatal: in-process notifications (e.g. launch errors) still work.
func (n *NotificationCenter) Start() {
	path := socketLocation()
	_ = os.Remove(path) // stale socket from a previous session
	ln, err := net.Listen("unix", path)
	if err != nil {
		return
	}
	n.mu.Lock()
	n.listener = ln
	n.socketPath = path
	n.stopped = false
	n.mu.Unlock()
	go n.acceptLoop(ln)
}

// Stop closes the socket and removes the socket file.
func (n *NotificationCenter) Stop() {
	n.mu.Lock()
	ln := n.listener
	path := n.socketPath
	n.stopped = true
	n.listener = nil
	n.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	if path != "" {
		_ = os.Remove(path)
	}
}

// acceptLoop reads one message per connection and posts it to the inbox.
func (n *NotificationCenter) acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go n.readConn(conn)
	}
}

// readConn reads a single notification (JSON object or plain text) and closes
// the connection. A line-oriented reader keeps the protocol trivial.
func (n *NotificationCenter) readConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var buf bytes.Buffer
	sc := bufio.NewScanner(ioReader{conn})
	sc.Buffer(make([]byte, 1024), 64*1024)
	for sc.Scan() {
		buf.Write(sc.Bytes())
		buf.WriteByte('\n')
	}
	raw := bytes.TrimSpace(buf.Bytes())
	if len(raw) == 0 {
		return
	}
	var msg notifyMessage
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Summary == "" {
		// Fallback: plain-text clients send just the summary.
		msg = notifyMessage{Summary: string(raw), Urgency: 1}
	}
	n.Post(msg.App, msg.Summary, msg.Body, msg.Urgency)
}

// ioReader adapts a net.Conn to io.Reader without importing io explicitly at
// the call site (bufio.Scanner only needs Read).
type ioReader struct{ conn net.Conn }

func (r ioReader) Read(p []byte) (int, error) { return r.conn.Read(p) }

// Post adds a notification to the inbox and raises a short-lived banner.
func (n *NotificationCenter) Post(app, summary, body string, urgency uint8) {
	n.mu.Lock()
	n.nextID++
	item := Notification{
		ID: n.nextID, App: app, Summary: summary, Body: body,
		Urgency: urgency, Time: time.Now(),
	}
	n.items = append([]Notification{item}, n.items...)
	if len(n.items) > 100 {
		n.items = n.items[:100]
	}
	lifetime := 6 * time.Second
	if urgency == 2 {
		lifetime = 12 * time.Second
	}
	n.banners = append(n.banners, banner{item, time.Now().Add(lifetime)})
	if len(n.banners) > 3 {
		n.banners = n.banners[len(n.banners)-3:]
	}
	n.mu.Unlock()
	n.sh.signalRedraw()
}

// UnreadCount returns the number of notifications not yet marked read.
func (n *NotificationCenter) UnreadCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	count := 0
	for _, it := range n.items {
		if !it.Read {
			count++
		}
	}
	return count
}

// Clear removes every notification from the inbox.
func (n *NotificationCenter) Clear() {
	n.mu.Lock()
	n.items = nil
	n.mu.Unlock()
	n.sh.signalRedraw()
}

// Tick expires old banners and returns true when anything changed.
func (n *NotificationCenter) Tick() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	kept := n.banners[:0]
	changed := false
	for _, b := range n.banners {
		if now.After(b.expires) {
			changed = true
			continue
		}
		kept = append(kept, b)
	}
	n.banners = kept
	return changed
}

// Active reports true; the shell controls visibility of the center.
func (n *NotificationCenter) Active() bool { return true }

// Close marks all notifications read when the center is dismissed.
func (n *NotificationCenter) Close() {
	n.mu.Lock()
	for i := range n.items {
		n.items[i].Read = true
	}
	n.mu.Unlock()
}

// DrawBanners draws the transient notification bubbles under the panel. It
// is called by the shell even when the notification center is closed.
func (n *NotificationCenter) DrawBanners(b *core.Buffer) {
	t := n.sh.theme
	n.mu.Lock()
	banners := append([]banner(nil), n.banners...)
	n.mu.Unlock()
	if len(banners) == 0 {
		return
	}
	w := min(320, b.Width/3)
	y := t.PanelHeight + 8 + n.sh.overlayOffset()
	for i := len(banners) - 1; i >= 0; i-- {
		nb := banners[i]
		h := t.RowHeight + 26
		if nb.n.Body != "" {
			h += t.LineHeight
		}
		r := core.NewRect(b.Width-w-8, y, w, h)
		fillRoundRect(b, r, t.Radius, t.SurfaceBG)
		strokeRoundRect(b, r, t.Radius, 1, t.Border, t.SurfaceBG)
		bar := core.NewRect(r.X, r.Y, 3, r.H)
		switch nb.n.Urgency {
		case 2:
			b.Fill(bar, t.Danger)
		case 0:
			b.Fill(bar, t.TextMuted)
		default:
			b.Fill(bar, t.Accent)
		}
		drawText(b, r.X+10, r.Y+8, ellipsize(nb.n.Summary, w-20, t), t.Text, 1, t)
		if nb.n.App != "" {
			drawTextRight(b, r.Right()-8, r.Y+8, ellipsize(nb.n.App, 80, t), t.TextMuted, 1, t)
		}
		drawText(b, r.X+10, r.Y+8+t.LineHeight, ellipsize(nb.n.Body, w-20, t), t.TextMuted, 1, t)
		y += h + 6
	}
}

// Draw renders the notification center panel into b.
func (n *NotificationCenter) Draw(b *core.Buffer) {
	t := n.sh.theme
	screen := n.sh.screenRect()
	w := min(360, screen.W-40)
	n.rect = core.NewRect(screen.W-w, t.PanelHeight+n.sh.overlayOffset(), w, screen.H-t.PanelHeight)
	b.Fill(n.rect, t.SurfaceBG)
	b.Fill(core.NewRect(n.rect.X, n.rect.Y, 1, n.rect.H), t.Border)

	header := core.NewRect(n.rect.X+12, n.rect.Y+12, n.rect.W-24, 28)
	drawText(b, header.X, header.Y+6, "Notifications", t.Text, 1, t)
	n.clearBtn = core.NewRect(header.Right()-64, header.Y, 64, 24)
	drawButton(b, n.clearBtn, "Clear", btnNormal, t)
	n.rows = n.rows[:0]

	n.mu.Lock()
	items := append([]Notification(nil), n.items...)
	n.mu.Unlock()

	list := core.NewRect(n.rect.X+8, header.Bottom()+8, n.rect.W-16, n.rect.H-60)
	rowH := t.RowHeight + t.LineHeight + 10
	visible := list.H / rowH
	for i := 0; i < visible && i < len(items); i++ {
		it := items[i]
		r := core.NewRect(list.X, list.Y+i*rowH, list.W, rowH-4)
		fillRoundRect(b, r, t.Radius, t.SurfaceAlt)
		if !it.Read {
			b.Fill(core.NewRect(r.X, r.Y, 3, r.H), t.Accent)
		}
		fg := t.Text
		if it.Read {
			fg = t.TextMuted
		}
		label := it.Summary
		if it.App != "" {
			label = it.App + ": " + it.Summary
		}
		drawText(b, r.X+10, r.Y+6, ellipsize(label, r.W-16, t), fg, 1, t)
		if it.Body != "" {
			drawText(b, r.X+10, r.Y+6+t.LineHeight, ellipsize(it.Body, r.W-16, t), t.TextMuted, 1, t)
		}
		n.rows = append(n.rows, r)
	}
	if len(items) == 0 {
		drawTextCentered(b, list, "No notifications", t.TextMuted, 1, t)
	}
	drawScrollbar(b, core.NewRect(list.Right()-3, list.Y, 3, list.H), 0, max(1, len(items)), max(1, visible), t)
}

// HandleEvent routes clicks in the notification center.
func (n *NotificationCenter) HandleEvent(e core.Event) bool {
	if keyPress(e) && e.Key.Key == keyEscape {
		n.sh.closeOverlay()
		return true
	}
	if e.Kind != core.EventPointerButton || e.Pointer.State != core.KeyPressed {
		return true
	}
	p := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
	if n.clearBtn.Contains(p) {
		n.Clear()
		return true
	}
	for _, r := range n.rows {
		if r.Contains(p) {
			n.mu.Lock()
			for i := range n.items {
				n.items[i].Read = true
			}
			n.mu.Unlock()
			n.sh.redraw()
			return true
		}
	}
	if !n.rect.Contains(p) {
		n.sh.closeOverlay()
	}
	return true
}
