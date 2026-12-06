package shell

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"lumen/core"
)

// DesktopEntry is the subset of a freedesktop .desktop file the launcher uses.
type DesktopEntry struct {
	Name      string
	Exec      string
	Comment   string
	Icon      string
	Type      string
	NoDisplay bool
	Hidden    bool
	Terminal  bool
	Path      string
}

// desktopDirs returns the directories searched for .desktop files in
// priority order.
func desktopDirs() []string {
	var dirs []string
	if data := os.Getenv("XDG_DATA_HOME"); data != "" {
		dirs = append(dirs, filepath.Join(data, "applications"))
	} else if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "applications"))
	}
	dirs = append(dirs, "/usr/local/share/applications", "/usr/share/applications")
	return dirs
}

// scanDesktopFiles reads every .desktop file and returns the visible
// applications, de-duplicated by desktop id (first directory wins).
func scanDesktopFiles() []DesktopEntry {
	seen := make(map[string]bool)
	var out []DesktopEntry
	for _, dir := range desktopDirs() {
		items, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, item := range items {
			if item.IsDir() || !strings.HasSuffix(item.Name(), ".desktop") {
				continue
			}
			id := item.Name()
			if seen[id] {
				continue
			}
			seen[id] = true
			path := filepath.Join(dir, id)
			entries := parseDesktopFile(path)
			out = append(out, entries...)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// parseDesktopFile parses one .desktop file. Only the [Desktop Entry] group
// is considered; malformed lines are ignored.
func parseDesktopFile(path string) []DesktopEntry {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var entries []DesktopEntry
	inGroup := false
	var e DesktopEntry
	flush := func() {
		if inGroup && e.Name != "" && !e.NoDisplay && !e.Hidden && (e.Type == "" || e.Type == "Application") {
			e.Path = path
			entries = append(entries, e)
		}
		e = DesktopEntry{}
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			flush()
			inGroup = line == "[Desktop Entry]"
			continue
		}
		if !inGroup {
			continue
		}
		i := strings.IndexByte(line, '=')
		if i < 0 {
			continue
		}
		key := strings.TrimSpace(line[:i])
		val := strings.TrimSpace(line[i+1:])
		switch key {
		case "Name":
			e.Name = val
		case "Exec":
			e.Exec = val
		case "Comment":
			e.Comment = val
		case "Icon":
			e.Icon = val
		case "Type":
			e.Type = val
		case "NoDisplay":
			e.NoDisplay = strings.EqualFold(val, "true")
		case "Hidden":
			e.Hidden = strings.EqualFold(val, "true")
		case "Terminal":
			e.Terminal = strings.EqualFold(val, "true")
		}
	}
	flush()
	return entries
}

// fuzzyScore returns a relevance score for query against candidate, or -1
// when the query is not a subsequence of the candidate. Higher is better:
// consecutive matches and matches on word boundaries are rewarded.
func fuzzyScore(query, candidate string) int {
	q := []rune(strings.ToLower(strings.TrimSpace(query)))
	c := []rune(strings.ToLower(candidate))
	if len(q) == 0 {
		return 1
	}
	qi, score, streak := 0, 0, 0
	last := -2
	for ci, r := range c {
		if qi >= len(q) {
			break
		}
		if r != q[qi] {
			streak = 0
			continue
		}
		score += 10
		if ci == last+1 {
			streak++
			score += streak * 5
		}
		if ci == 0 || unicode.IsSpace(c[ci-1]) || c[ci-1] == '-' || c[ci-1] == '_' {
			score += 12
		}
		last = ci
		qi++
	}
	if qi != len(q) {
		return -1
	}
	// Prefer shorter candidates when scores are close.
	return score - len(c)/4
}

// parseExec tokenizes an Exec line, honoring double quotes and dropping
// freedesktop field codes (%f, %F, %u, %U, %i, %c, %k).
func parseExec(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == '"':
			inQuote = !inQuote
		case !inQuote && unicode.IsSpace(r):
			flush()
		case !inQuote && r == '%':
			// The next rune is a field code; skip it and any following token.
			escaped = true
			cur.WriteRune('%')
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	// Remove leftover "%" markers produced by field codes.
	clean := out[:0]
	for _, arg := range out {
		arg = strings.ReplaceAll(arg, "%", "")
		if arg != "" {
			clean = append(clean, arg)
		}
	}
	return clean
}

// Launch starts an application described by e. Errors are returned so the
// caller can surface them (the shell logs them to stderr).
func (e DesktopEntry) Launch() error {
	args := parseExec(e.Exec)
	if len(args) == 0 {
		return os.ErrInvalid
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = os.Getenv("HOME")
	cmd.Env = os.Environ()
	return cmd.Start()
}

// Launcher is the application launcher overlay.
type Launcher struct {
	sh        *Shell
	entries   []DesktopEntry
	query     string
	results   []int
	selection int
	rect      core.Rect
	rows      []core.Rect
}

// NewLauncher builds a launcher and indexes the installed applications.
func NewLauncher(sh *Shell) *Launcher {
	l := &Launcher{sh: sh, entries: scanDesktopFiles()}
	l.refresh()
	return l
}

// Active reports true; visibility is controlled by the shell.
func (l *Launcher) Active() bool { return true }

// Close clears the search query so the next open starts fresh.
func (l *Launcher) Close() { l.query = ""; l.refresh() }

// refresh recomputes the fuzzy-search result list.
func (l *Launcher) refresh() {
	type hit struct {
		idx   int
		score int
	}
	var hits []hit
	for i, e := range l.entries {
		score := fuzzyScore(l.query, e.Name)
		if score < 0 && l.query != "" {
			score = fuzzyScore(l.query, e.Comment)
			if score >= 0 {
				score -= 20 // comments rank below names
			}
		}
		if score >= 0 {
			hits = append(hits, hit{i, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	l.results = l.results[:0]
	for _, h := range hits {
		l.results = append(l.results, h.idx)
	}
	if l.selection >= len(l.results) {
		l.selection = len(l.results) - 1
	}
	if l.selection < 0 {
		l.selection = 0
	}
}

// Draw renders the launcher window into b.
func (l *Launcher) Draw(b *core.Buffer) {
	t := l.sh.theme
	screen := l.sh.screenRect()
	w := min(640, screen.W-80)
	h := min(540, screen.H-80)
	l.rect = core.NewRect((screen.W-w)/2, (screen.H-h)/2+l.sh.overlayOffset(), w, h)
	fillRoundRect(b, l.rect, t.Radius+4, t.Scrim)
	strokeRoundRect(b, l.rect, t.Radius+4, 1, t.Border, t.SurfaceBG)

	// Search field.
	field := core.NewRect(l.rect.X+12, l.rect.Y+12, l.rect.W-24, 40)
	drawTextField(b, field, l.query, "Search applications…", true, t)

	// Results list.
	list := core.NewRect(l.rect.X+12, field.Bottom()+8, l.rect.W-24, l.rect.Bottom()-field.Bottom()-48)
	b.Fill(list, t.SurfaceBG)
	rowH := t.RowHeight + 6
	visible := list.H / rowH
	l.rows = l.rows[:0]
	for i := 0; i < visible && i < len(l.results); i++ {
		idx := l.results[i]
		e := l.entries[idx]
		r := core.NewRect(list.X+2, list.Y+i*rowH, list.W-4, rowH)
		if i == l.selection {
			b.Fill(r, t.SelectionBG)
		}
		drawIcon(b, r.X+6, r.Y+6, t.IconSize, iconApp, t.SelectionText, t)
		fg := t.Text
		if i == l.selection {
			fg = t.SelectionText
		}
		drawText(b, r.X+28, r.Y+5, ellipsize(e.Name, r.W-40, t), fg, 1, t)
		if e.Comment != "" {
			drawText(b, r.X+28, r.Y+21, ellipsize(e.Comment, r.W-40, t), t.TextMuted, 1, t)
		}
		l.rows = append(l.rows, r)
	}
	if len(l.results) == 0 {
		drawTextCentered(b, list, "No matching applications", t.TextMuted, 1, t)
	}

	// Footer hints.
	footer := core.NewRect(l.rect.X+12, l.rect.Bottom()-30, l.rect.W-24, 22)
	drawDivider(b, footer.X, footer.Y-4, footer.W, t.Border)
	drawText(b, footer.X, footer.Y+2, "Up/Down select   Enter launch   Esc close", t.TextMuted, 1, t)
	drawTextRight(b, footer.Right(), footer.Y+2, strconvItoa(len(l.results))+" apps", t.TextMuted, 1, t)
}

// strconvItoa is a tiny local helper to avoid another import at the call site.
func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// launchSelected starts the highlighted application and closes the launcher.
func (l *Launcher) launchSelected() {
	if l.selection < 0 || l.selection >= len(l.results) {
		return
	}
	e := l.entries[l.results[l.selection]]
	if err := e.Launch(); err != nil {
		// The shell reports launch failures through the notification inbox so
		// the user sees them without a console.
		l.sh.notifications.Post("Launcher", "Could not launch "+e.Name, err.Error(), 2)
	}
	l.sh.closeOverlay()
}

// HandleEvent routes keyboard and pointer events while the launcher is open.
func (l *Launcher) HandleEvent(e core.Event) bool {
	if keyPress(e) {
		switch e.Key.Key {
		case keyEscape:
			l.sh.closeOverlay()
			return true
		case keyReturn:
			l.launchSelected()
			return true
		case keyUp:
			if l.selection > 0 {
				l.selection--
			}
			return true
		case keyDown:
			if l.selection < len(l.results)-1 {
				l.selection++
			}
			return true
		case keyBackspace:
			r := []rune(l.query)
			if len(r) > 0 {
				l.query = string(r[:len(r)-1])
				l.selection = 0
				l.refresh()
			}
			return true
		}
		// Printable characters extend the search query.
		if e.Key.Text != "" && !isNavKey(e.Key.Key) {
			for _, r := range e.Key.Text {
				if unicode.IsPrint(r) {
					l.query += string(r)
				}
			}
			l.selection = 0
			l.refresh()
			return true
		}
	}
	if e.Kind == core.EventPointerButton && e.Pointer.State == core.KeyPressed {
		p := core.Point{X: e.Pointer.X, Y: e.Pointer.Y}
		if !l.rect.Contains(p) {
			l.sh.closeOverlay()
			return true
		}
		for i, r := range l.rows {
			if r.Contains(p) {
				if l.selection == i {
					l.launchSelected()
				} else {
					l.selection = i
					l.sh.redraw()
				}
				return true
			}
		}
	}
	return true
}
