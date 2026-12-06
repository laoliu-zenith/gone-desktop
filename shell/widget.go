package shell

import (
	"math"
	"strings"

	"lumen/core"
	"lumen/render"
)

// This file contains the small drawing primitives shared by every shell
// surface. All text goes through drawText so the single call into
// lumen/render is easy to keep consistent (and easy to adapt if the font
// backend changes).

// drawText renders s at (x,y) with the given color and pixel scale. The
// optional Theme argument lets call sites pass their theme uniformly; text
// rendering itself only depends on the scale.
func drawText(b *core.Buffer, x, y int, s string, c core.Color, scale int, _ ...Theme) {
	if b == nil || s == "" {
		return
	}
	if scale <= 0 {
		scale = 1
	}
	render.DrawText(b, x, y, s, c, scale)
}

// textWidth measures s with the same vector font DrawText uses, so right-
// aligned and centered layout stays accurate with proportional glyphs.
func textWidth(s string, scale int, t Theme) int {
	return render.TextWidth(s, scale)
}

// drawTextRight renders text so its right edge lands at x.
func drawTextRight(b *core.Buffer, x, y int, s string, c core.Color, scale int, t Theme) {
	drawText(b, x-textWidth(s, scale, t), y, s, c, scale)
}

// drawTextCentered renders text centered inside r on its baseline.
func drawTextCentered(b *core.Buffer, r core.Rect, s string, c core.Color, scale int, t Theme) {
	w := textWidth(s, scale, t)
	drawText(b, r.X+(r.W-w)/2, r.Y+(r.H-t.LineHeight*scale)/2, s, c, scale)
}

// fillRoundRect paints a rectangle with circular corners. core.Buffer only
// exposes Fill/Stroke, so each corner row is one horizontal span derived
// from the circle equation. This gives smooth quarter-arcs instead of the
// 45-degree chamfer the old implementation produced.
func fillRoundRect(b *core.Buffer, r core.Rect, radius int, c core.Color) {
	if b == nil || r.IsEmpty() {
		return
	}
	if radius <= 0 {
		b.Fill(r, c)
		return
	}
	radius = min(radius, min(r.W, r.H)/2)
	if radius <= 1 {
		b.Fill(r, c)
		return
	}
	// Middle rows need no clipping.
	b.Fill(core.NewRect(r.X, r.Y+radius, r.W, r.H-2*radius), c)
	rr := float64(radius) * float64(radius)
	for i := 0; i < radius; i++ {
		dy := float64(radius - i)
		dx := int(math.Sqrt(max(0, rr-dy*dy)))
		inset := radius - dx
		span := r.W - 2*inset
		if span <= 0 {
			continue
		}
		b.Fill(core.NewRect(r.X+inset, r.Y+i, span, 1), c)
		b.Fill(core.NewRect(r.X+inset, r.Bottom()-1-i, span, 1), c)
	}
}

// fillRoundRectTop rounds only the top corners, for title bars inside a
// rounded surface. fillRoundRectBottom does the same for footers.
func fillRoundRectTop(b *core.Buffer, r core.Rect, radius int, c core.Color) {
	fillRoundRectHalf(b, r, radius, c, true)
}

func fillRoundRectBottom(b *core.Buffer, r core.Rect, radius int, c core.Color) {
	fillRoundRectHalf(b, r, radius, c, false)
}

func fillRoundRectHalf(b *core.Buffer, r core.Rect, radius int, c core.Color, top bool) {
	if b == nil || r.IsEmpty() {
		return
	}
	radius = min(radius, min(r.W, r.H)/2)
	if radius <= 0 {
		b.Fill(r, c)
		return
	}
	if top {
		b.Fill(core.NewRect(r.X, r.Y+radius, r.W, r.H-radius), c)
	} else {
		b.Fill(core.NewRect(r.X, r.Y, r.W, r.H-radius), c)
	}
	rr := float64(radius) * float64(radius)
	for i := 0; i < radius; i++ {
		dy := float64(radius - i)
		dx := int(math.Sqrt(max(0, rr-dy*dy)))
		inset := radius - dx
		span := r.W - 2*inset
		if span <= 0 {
			continue
		}
		y := r.Y + i
		if !top {
			y = r.Bottom() - 1 - i
		}
		b.Fill(core.NewRect(r.X+inset, y, span, 1), c)
	}
}

// strokeRoundRect draws a rounded border and fills the interior with bg.
func strokeRoundRect(b *core.Buffer, r core.Rect, radius, width int, border, bg core.Color) {
	if b == nil || r.IsEmpty() {
		return
	}
	fillRoundRect(b, r, radius, border)
	inner := r.Shrink(width)
	if !inner.IsEmpty() {
		fillRoundRect(b, inner, max(0, radius-width), bg)
	}
}

// Button state used by drawButton.
const (
	btnNormal = iota
	btnHover
	btnPressed
	btnDisabled
)

// drawButton paints a labeled button and returns its text color.
func drawButton(b *core.Buffer, r core.Rect, label string, state int, t Theme) {
	bg := t.SurfaceAlt
	fg := t.Text
	border := t.Border
	switch state {
	case btnHover:
		bg = core.Mix(t.SurfaceAlt, t.Accent, 36)
		border = t.Accent
	case btnPressed:
		bg = core.Mix(t.SurfaceAlt, t.Accent, 80)
		border = t.Accent
		fg = t.AccentText
	case btnDisabled:
		bg = t.SurfaceBG
		fg = t.TextMuted
	}
	strokeRoundRect(b, r, t.Radius, 1, border, bg)
	drawTextCentered(b, r, label, fg, 1, t)
}

// drawTextField paints a single-line text field. When focused it draws a
// caret after the visible value.
func drawTextField(b *core.Buffer, r core.Rect, value, placeholder string, focused bool, t Theme) {
	border := t.Border
	if focused {
		border = t.Accent
	}
	strokeRoundRect(b, r, t.Radius, 1, border, t.FieldBG)
	baseline := r.Y + (r.H-t.LineHeight)/2
	if value == "" && !focused {
		drawText(b, r.X+t.Pad, baseline, placeholder, t.TextMuted, 1, t)
		return
	}
	drawText(b, r.X+t.Pad, baseline, value, t.Text, 1, t)
	if focused {
		cx := r.X + t.Pad + textWidth(value, 1, t)
		b.Fill(core.NewRect(cx, baseline, 1, t.LineHeight), t.Accent)
	}
}

// drawDivider paints a one-pixel horizontal rule.
func drawDivider(b *core.Buffer, x, y, w int, c core.Color) {
	b.Fill(core.NewRect(x, y, w, 1), c)
}

// drawCheck paints a small checkbox at r.
func drawCheck(b *core.Buffer, r core.Rect, checked bool, t Theme) {
	fillRoundRect(b, r, 3, t.FieldBG)
	b.Stroke(r, t.Border, 1)
	if !checked {
		return
	}
	// A simple tick: two descending spans.
	y := r.Y + r.H/2
	b.Fill(core.NewRect(r.X+3, y, 3, 2), t.Accent)
	b.Fill(core.NewRect(r.X+5, y+1, 3, 2), t.Accent)
	b.Fill(core.NewRect(r.X+7, y, 5, 2), t.Accent)
}

// drawScrollbar paints a thin vertical scrollbar for a list.
func drawScrollbar(b *core.Buffer, track core.Rect, offset, total, visible int, t Theme) {
	if total <= visible || track.W <= 0 {
		return
	}
	trackH := track.H
	thumbH := max(8, trackH*visible/total)
	pos := trackH * offset / total
	if pos+thumbH > trackH {
		pos = trackH - thumbH
	}
	b.Fill(core.NewRect(track.X, track.Y, track.W, trackH), t.SurfaceAlt)
	fillRoundRect(b, core.NewRect(track.X, track.Y+pos, track.W, thumbH), track.W/2, t.TextMuted)
}

// Icon kinds understood by drawIcon. Keeping them as strings makes the
// settings and panel layouts readable at the call site.
const (
	iconGrid      = "grid"
	iconSearch    = "search"
	iconBell      = "bell"
	iconSettings  = "settings"
	iconWifi      = "wifi"
	iconBattery   = "battery"
	iconVolume    = "volume"
	iconPower     = "power"
	iconClose     = "close"
	iconLock      = "lock"
	iconWorkspace = "workspace"
	iconLeft      = "left"
	iconRight     = "right"
	iconCheck     = "check"
	iconApp       = "app"
	iconStore     = "store"
)

// drawIcon paints a small vector icon anchored at (x,y) with size px.
func drawIcon(b *core.Buffer, x, y int, size int, kind string, c core.Color, t Theme) {
	if b == nil || size <= 0 {
		return
	}
	s := size
	// Helpers local to one icon so the geometry stays readable.
	hline := func(x0, x1, yy int) { b.Fill(core.NewRect(x0, yy, x1-x0+1, 1), c) }
	vline := func(y0, y1, xx int) { b.Fill(core.NewRect(xx, y0, 1, y1-y0+1), c) }
	switch kind {
	case iconGrid:
		for ry := 0; ry < 3; ry++ {
			for rx := 0; rx < 3; rx++ {
				b.Fill(core.NewRect(x+rx*s/3+s/12, y+ry*s/3+s/12, max(2, s/6), max(2, s/6)), c)
			}
		}
	case iconSearch:
		r := max(2, s/3)
		cx, cy := x+r, y+r
		for a := 0; a < 360; a += 20 {
			rad := float64(a) * 3.14159 / 180
			px := cx + int(float64(r)*cosApprox(rad))
			py := cy + int(float64(r)*sinApprox(rad))
			b.Fill(core.NewRect(px, py, 1, 1), c)
		}
		for i := 0; i < s/3; i++ {
			b.Fill(core.NewRect(cx+r-1-i, cy+r-1-i, 2, 2), c)
		}
	case iconBell:
		b.Fill(core.NewRect(x+s/4, y+2, s/2, s-s/4), c)
		b.Fill(core.NewRect(x+s/2-1, y, 2, 2), c)
		hline(x+s/6, x+s-s/6, y+s-s/4+1)
	case iconSettings:
		cx, cy := x+s/2, y+s/2
		r := max(2, s/3)
		for a := 0; a < 360; a += 45 {
			rad := float64(a) * 3.14159 / 180
			px := cx + int(float64(r)*cosApprox(rad))
			py := cy + int(float64(r)*sinApprox(rad))
			b.Fill(core.NewRect(px-1, py-1, 3, 3), c)
			b.Fill(core.NewRect(cx+int(float64(r/2)*cosApprox(rad)), cy+int(float64(r/2)*sinApprox(rad)), 2, 2), c)
		}
		b.Fill(core.NewRect(cx-r/2, cy-r/2, r, r), c)
	case iconWifi:
		for row := 0; row < 3; row++ {
			yy := y + row*s/3
			span := (3 - row) * s / 4
			hline(x+s/2-span, x+s/2+span, yy)
		}
		b.Fill(core.NewRect(x+s/2-1, y+s-2, 2, 2), c)
	case iconBattery:
		b.Stroke(core.NewRect(x, y+2, s-2, s-4), c, 1)
		b.Fill(core.NewRect(x+s-1, y+s/3, 2, s/3), c)
		b.Fill(core.NewRect(x+2, y+4, (s-6)*3/4, s-8), c)
	case iconVolume:
		b.Fill(core.NewRect(x, y+s/3, 2, s/3), c)
		b.Fill(core.NewRect(x+2, y+s/4, 2, s/2), c)
		b.Fill(core.NewRect(x+4, y, s/4, s), c)
		for i := 0; i < s/4; i++ {
			b.Fill(core.NewRect(x+s/2+i, y+s/2-i, 1, 2*i+1), c)
		}
	case iconPower:
		cx, cy := x+s/2, y+s/2
		r := s/2 - 1
		for a := 40; a <= 320; a += 20 {
			rad := float64(a) * 3.14159 / 180
			b.Fill(core.NewRect(cx+int(float64(r)*cosApprox(rad)), cy+int(float64(r)*sinApprox(rad)), 2, 2), c)
		}
		vline(y+1, cy-2, cx)
	case iconClose:
		for i := 0; i < s; i++ {
			b.Fill(core.NewRect(x+i, y+i, 1, 1), c)
			b.Fill(core.NewRect(x+s-1-i, y+i, 1, 1), c)
		}
	case iconLock:
		// Shackle.
		b.Stroke(core.NewRect(x+s/4, y, s/2, s/2), c, 1)
		b.Fill(core.NewRect(x+s/4, y+s/4, s/2, s/2), c)
		fillRoundRect(b, core.NewRect(x+1, y+s/2-1, s-2, s/2), 2, c)
	case iconWorkspace:
		b.Stroke(core.NewRect(x, y, s*2/3, s*2/3), c, 1)
		b.Stroke(core.NewRect(x+s/3, y+s/3, s*2/3, s*2/3), c, 1)
	case iconLeft, iconRight:
		dir := 1
		if kind == iconLeft {
			dir = -1
		}
		for i := 0; i < s/2; i++ {
			span := s/2 - i
			xx := x + s/2 + dir*i
			if dir < 0 {
				xx = x + s/2 - i
			}
			b.Fill(core.NewRect(xx, y+s/2-span, 1, 2*span), c)
		}
	case iconStore:
		// A shopping bag: rounded body plus a small handle arc.
		fillRoundRect(b, core.NewRect(x+2, y+4, s-4, s-5), max(2, s/6), c)
		for i := 0; i < s/4; i++ {
			yOff := y + 4 - i/2
			b.Fill(core.NewRect(x+s/2-s/5+i/3, yOff, max(1, s/10), 2), c)
			b.Fill(core.NewRect(x+s/2+s/5-i/3, yOff, max(1, s/10), 2), c)
		}
	case iconCheck:
		b.Fill(core.NewRect(x+1, y+s/2, s/4, 2), c)
		b.Fill(core.NewRect(x+s/4, y+s/2+1, s/4, 2), c)
		b.Fill(core.NewRect(x+s/2, y+s/4, s/2, 2), c)
	default:
		if kind != iconApp {
			return
		}
		drawAppIcon(b, x, y, s, "", t)
	}
}

// appIconColors is a small modern palette used by generated launcher icons.
var appIconColors = []core.Color{
	core.RGB(88, 166, 255), core.RGB(86, 204, 142), core.RGB(245, 183, 77),
	core.RGB(197, 134, 245), core.RGB(72, 201, 197), core.RGB(236, 95, 103),
}

// drawAppIcon paints a distinct, asset-free icon derived from seed. It never
// falls back to a question mark: every application gets a colored tile with
// a small geometric monogram.
func drawAppIcon(b *core.Buffer, x, y, s int, seed string, t Theme) {
	if b == nil || s <= 0 {
		return
	}
	var h uint32 = 2166136261
	for i := 0; i < len(seed); i++ {
		h = (h ^ uint32(seed[i])) * 16777619
	}
	if seed == "" {
		h = 0x9e3779b9
	}
	base := appIconColors[int(h>>16)%len(appIconColors)]
	r := core.NewRect(x, y, s, s)
	fillRoundRect(b, r, max(2, s/4), core.Mix(t.SurfaceBG, base, 78))
	// A light diagonal highlight gives the tile depth.
	for i := 0; i < s/2; i++ {
		b.Fill(core.NewRect(x+i, y, max(1, s/6-i/2), max(1, s/3-i/3)), core.Mix(core.Mix(t.SurfaceBG, base, 78), core.White, 18))
	}
	ink := core.White
	mid := r.Center()
	switch h % 4 {
	case 0: // three bars
		for i := 0; i < 3; i++ {
			w := s - 6 - i*3
			b.Fill(core.NewRect(x+3, y+4+i*(s-8)/3, max(2, w), max(1, s/9)), ink)
		}
	case 1: // concentric rings
		for i, rad := range []int{s / 4, s / 3} {
			strokeCircle(b, mid.X, mid.Y, rad, 1, core.Mix(ink, base, uint8(i*30)))
		}
		b.Fill(core.NewRect(mid.X-1, mid.Y-1, 2, 2), ink)
	case 2: // diagonal + dot
		for i := 0; i < s-6; i++ {
			b.Fill(core.NewRect(x+3+i, y+s-6-i, 2, 2), ink)
		}
		b.Fill(core.NewRect(x+s-7, y+3, max(2, s/5), max(2, s/5)), ink)
	default: // four squares, one highlighted
		q := max(2, (s-6)/2)
		for ry := 0; ry < 2; ry++ {
			for rx := 0; rx < 2; rx++ {
				c := core.Mix(ink, base, 40)
				if uint32(rx+2*ry) == h%4 {
					c = ink
				}
				b.Fill(core.NewRect(x+3+rx*(q+2), y+3+ry*(q+2), q, q), c)
			}
		}
	}
}

// strokeCircle draws a thin ring outline with alpha blending.
func strokeCircle(b *core.Buffer, cx, cy, rad, width int, c core.Color) {
	if rad <= 0 {
		return
	}
	for dy := -rad; dy <= rad; dy++ {
		v := rad*rad - dy*dy
		if v < 0 {
			continue
		}
		dx := int(math.Sqrt(float64(v)))
		for _, px := range []int{cx - dx, cx + dx} {
			for w := 0; w < width; w++ {
				x, y := px+w, cy+dy
				if x >= 0 && y >= 0 && x < b.Width && y < b.Height {
					b.SetPixel(x, y, core.Blend(b.Pixel(x, y), c))
				}
			}
		}
	}
}

// cosApprox and sinApprox avoid a math import in the hot icon paths while
// still giving smooth enough arcs for 16px glyphs.
func cosApprox(rad float64) float64 {
	n := int(rad/(2*3.14159)*360) % 360
	if n < 0 {
		n += 360
	}
	return cosTable[n]
}

func sinApprox(rad float64) float64 {
	n := int(rad/(2*3.14159)*360) % 360
	if n < 0 {
		n += 360
	}
	return sinTable[n]
}

var (
	cosTable [360]float64
	sinTable [360]float64
)

func init() {
	const step = 3.14159 / 180
	for i := 0; i < 360; i++ {
		cosTable[i] = float64(int(10000*cosTaylor(float64(i)*step))) / 10000
		sinTable[i] = float64(int(10000*sinTaylor(float64(i)*step))) / 10000
	}
}

// Small Taylor series with enough terms for |x| <= 2*pi.
func cosTaylor(x float64) float64 {
	for x > 3.14159 {
		x -= 2 * 3.14159
	}
	for x < -3.14159 {
		x += 2 * 3.14159
	}
	x2 := x * x
	return 1 - x2/2 + x2*x2/24 - x2*x2*x2/720 + x2*x2*x2*x2/40320
}

func sinTaylor(x float64) float64 {
	for x > 3.14159 {
		x -= 2 * 3.14159
	}
	for x < -3.14159 {
		x += 2 * 3.14159
	}
	x2 := x * x
	return x - x*x2/6 + x*x2*x2/120 - x*x2*x2*x2/5040
}

// ellipsize truncates s to fit width w and appends an ellipsis when needed.
func ellipsize(s string, w int, t Theme) string {
	if textWidth(s, 1, t) <= w {
		return s
	}
	const suffix = "…"
	avail := w - render.TextWidth(suffix, 1)
	if avail <= 0 {
		return ""
	}
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	used := 0
	for _, r := range runes {
		rw := render.TextWidth(string(r), 1)
		if used+rw > avail {
			break
		}
		out = append(out, r)
		used += rw
	}
	return strings.TrimRight(string(out), " ") + suffix
}
