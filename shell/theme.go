// Package shell implements the gone-desktop graphic shell: the top panel,
// application launcher, notification center, settings, workspace overview and
// the global shortcut layer. Everything is drawn into a single screen-sized
// core.Buffer that the compositor composites above client windows.
package shell

import "lumen/core"

// Theme collects every color and metric the shell widgets use. Keeping the
// palette in one value lets the appearance settings swap the whole look with
// a single assignment.
type Theme struct {
	Name string

	PanelBG       core.Color
	PanelBorder   core.Color
	PanelText     core.Color
	PanelMuted    core.Color
	Accent        core.Color
	AccentText    core.Color
	SurfaceBG     core.Color
	SurfaceAlt    core.Color
	Border        core.Color
	Text          core.Color
	TextMuted     core.Color
	SelectionBG   core.Color
	SelectionText core.Color
	Danger        core.Color
	Success       core.Color
	Warning       core.Color
	Scrim         core.Color
	FieldBG       core.Color

	PanelHeight int
	RowHeight   int
	Pad         int
	Radius      int
	IconSize    int
	LineHeight  int
	CharWidth   int
}

// DarkTheme is the default look: a translucent dark panel and dark surfaces.
func DarkTheme() Theme {
	return Theme{
		Name:          "dark",
		PanelBG:       core.RGBA(24, 26, 32, 232),
		PanelBorder:   core.RGBA(58, 62, 72, 180),
		PanelText:     core.RGB(232, 234, 237),
		PanelMuted:    core.RGB(154, 160, 170),
		Accent:        core.RGB(88, 166, 255),
		AccentText:    core.White,
		SurfaceBG:     core.RGBA(30, 33, 41, 248),
		SurfaceAlt:    core.RGBA(38, 42, 52, 248),
		Border:        core.RGB(66, 70, 82),
		Text:          core.RGB(232, 234, 237),
		TextMuted:     core.RGB(154, 160, 170),
		SelectionBG:   core.RGB(52, 96, 148),
		SelectionText: core.White,
		Danger:        core.RGB(236, 95, 103),
		Success:       core.RGB(86, 204, 142),
		Warning:       core.RGB(245, 183, 77),
		Scrim:         core.RGBA(8, 10, 14, 150),
		FieldBG:       core.RGB(22, 24, 30),
		PanelHeight:   36,
		RowHeight:     34,
		Pad:           10,
		Radius:        8,
		IconSize:      16,
		LineHeight:    16,
		CharWidth:     7,
	}
}

// LightTheme is a bright alternative selected from the appearance settings.
func LightTheme() Theme {
	t := DarkTheme()
	t.Name = "light"
	t.PanelBG = core.RGBA(244, 246, 249, 236)
	t.PanelBorder = core.RGBA(180, 186, 196, 180)
	t.PanelText = core.RGB(28, 32, 40)
	t.PanelMuted = core.RGB(92, 98, 110)
	t.Accent = core.RGB(32, 112, 220)
	t.SurfaceBG = core.RGBA(252, 252, 254, 250)
	t.SurfaceAlt = core.RGBA(236, 239, 244, 250)
	t.Border = core.RGB(198, 203, 212)
	t.Text = core.RGB(28, 32, 40)
	t.TextMuted = core.RGB(92, 98, 110)
	t.SelectionBG = core.RGB(200, 220, 248)
	t.SelectionText = core.RGB(20, 50, 90)
	t.FieldBG = core.RGB(255, 255, 255)
	return t
}

// ThemeByName resolves a persisted theme name, falling back to the dark theme.
func ThemeByName(name string) Theme {
	switch name {
	case "light":
		return LightTheme()
	default:
		return DarkTheme()
	}
}

// WithAccent returns t with a new accent color applied.
func (t Theme) WithAccent(c core.Color) Theme {
	t.Accent = c
	return t
}

// WithRadius applies the configured corner radius. A radius of zero (or
// rounded corners disabled) keeps surfaces square for a stricter look.
func (t Theme) WithRadius(radius int, rounded bool) Theme {
	if !rounded || radius < 0 {
		radius = 0
	}
	t.Radius = min(radius, 32)
	return t
}
