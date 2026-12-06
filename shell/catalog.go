package shell

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AppInfo is one installable application in the marketplace catalog.
type AppInfo struct {
	Name        string `json:"name"`
	Package     string `json:"package"`
	Description string `json:"description"`
	Category    string `json:"category"`
}

// builtinCatalog ships with the shell so the store is useful without a
// network connection or a separately installed catalog file. Package names
// are Debian packages understood by the toge backend.
var builtinCatalog = []AppInfo{
	{Name: "Firefox", Package: "firefox-esr", Description: "Web browser", Category: "Web"},
	{Name: "Chromium", Package: "chromium", Description: "Web browser", Category: "Web"},
	{Name: "Thunderbird", Package: "thunderbird", Description: "Mail client", Category: "Web"},
	{Name: "curl", Package: "curl", Description: "Command-line HTTP client", Category: "System"},
	{Name: "htop", Package: "htop", Description: "Interactive process viewer", Category: "System"},
	{Name: "Git", Package: "git", Description: "Version control system", Category: "Development"},
	{Name: "Vim", Package: "vim", Description: "Text editor", Category: "Development"},
	{Name: "Python", Package: "python3", Description: "Python interpreter", Category: "Development"},
	{Name: "GIMP", Package: "gimp", Description: "Image editor", Category: "Graphics"},
	{Name: "Inkscape", Package: "inkscape", Description: "Vector graphics editor", Category: "Graphics"},
	{Name: "ImageMagick", Package: "imagemagick", Description: "Image conversion tools", Category: "Graphics"},
	{Name: "VLC", Package: "vlc", Description: "Media player", Category: "Audio"},
	{Name: "Audacity", Package: "audacity", Description: "Audio editor", Category: "Audio"},
	{Name: "mpv", Package: "mpv", Description: "Media player", Category: "Audio"},
	{Name: "LibreOffice", Package: "libreoffice", Description: "Office suite", Category: "Office"},
	{Name: "Evince", Package: "evince", Description: "PDF viewer", Category: "Office"},
	{Name: "SuperTux", Package: "supertux", Description: "Platform game", Category: "Games"},
	{Name: "Chess", Package: "stockfish", Description: "Chess engine", Category: "Games"},
}

// catalogPaths lists the local catalog files, in priority order.
func catalogPaths() []string {
	var out []string
	if base := os.Getenv("XDG_DATA_HOME"); base != "" {
		out = append(out, filepath.Join(base, "gone-desktop", "apps.json"))
	} else if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".local", "share", "gone-desktop", "apps.json"))
	}
	return append(out,
		"/usr/local/share/gone-desktop/apps.json",
		"/usr/share/gone-desktop/apps.json")
}

// loadCatalog reads GONE_APPS_CATALOG (a path or URL) if set, then the first
// available local catalog file, falling back to the built-in list.
func loadCatalog() []AppInfo {
	if src := os.Getenv("GONE_APPS_CATALOG"); src != "" {
		if apps, err := fetchCatalog(src); err == nil && len(apps) > 0 {
			return apps
		}
	}
	for _, path := range catalogPaths() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var apps []AppInfo
		if err := json.Unmarshal(data, &apps); err == nil && len(apps) > 0 {
			return apps
		}
	}
	return builtinCatalog
}

func fetchCatalog(src string) ([]AppInfo, error) {
	var data []byte
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get(src)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, io.ErrUnexpectedEOF
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		data, err = os.ReadFile(src)
		if err != nil {
			return nil, err
		}
	}
	var apps []AppInfo
	if err := json.Unmarshal(data, &apps); err != nil {
		return nil, err
	}
	return apps, nil
}

// filterCatalog applies a case-insensitive substring match across all fields.
func filterCatalog(apps []AppInfo, query string) []AppInfo {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return apps
	}
	out := make([]AppInfo, 0, len(apps))
	for _, a := range apps {
		if strings.Contains(strings.ToLower(a.Name), q) ||
			strings.Contains(strings.ToLower(a.Package), q) ||
			strings.Contains(strings.ToLower(a.Category), q) ||
			strings.Contains(strings.ToLower(a.Description), q) {
			out = append(out, a)
		}
	}
	return out
}
