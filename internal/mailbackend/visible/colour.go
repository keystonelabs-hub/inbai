// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"
)

// rgba is a colour. r, g and b run from 0 to 255 and a from 0 to 1.
type rgba struct{ r, g, b, a float64 }

var (
	black    = rgba{0, 0, 0, 1}
	white    = rgba{255, 255, 255, 1}
	linkBlue = rgba{0, 0, 238, 1}

	// A dark page is #121212 in some browsers and #1e1e1e in others.
	darkPage = rgba{24, 24, 24, 1}
)

type colourKind uint8

const (
	colourBad     colourKind = iota // not a colour: the declaration is ignored
	colourValue                     // a colour this package can read
	colourInherit                   // currentcolor, inherit and the like
	colourInitial                   // the initial value of the property
	colourOpaque                    // a valid colour this package cannot work out
)

// opaqueColourFuncs are colour functions that are valid CSS and are not worked out here.
var opaqueColourFuncs = []string{
	"lab(", "lch(", "oklab(", "oklch(", "hwb(", "color-mix(",
	"device-cmyk(", "contrast-color(", "-webkit-", "-moz-",
}

// parseColour reads a CSS colour. s is lower case and trimmed.
func parseColour(s string) (rgba, colourKind) {
	switch s {
	case "":
		return rgba{}, colourBad
	case "transparent":
		return rgba{}, colourValue
	case "currentcolor", "inherit", "unset", "revert", "revert-layer":
		return rgba{}, colourInherit
	case "initial":
		return rgba{}, colourInitial
	}
	if isOpaque(s) {
		return rgba{}, colourOpaque
	}
	if s[0] == '#' {
		c, ok := hexColour(s[1:])
		if !ok {
			return rgba{}, colourBad
		}
		return c, colourValue
	}
	if v, ok := namedColours[s]; ok {
		return rgba{float64(v >> 16), float64(v >> 8 & 0xFF), float64(v & 0xFF), 1}, colourValue
	}
	if v, ok := systemColours[s]; ok {
		if v < 0 {
			return rgba{}, colourOpaque
		}
		return rgba{float64(v >> 16), float64(v >> 8 & 0xFF), float64(v & 0xFF), 1}, colourValue
	}
	if strings.ContainsAny(s, "[]{}\"'") { // no colour has one of these in it
		return rgba{}, colourBad
	}
	if strings.HasPrefix(s, "light-dark(") {
		if rest, ok := readColour(s); !ok || rest != "" {
			return rgba{}, colourBad
		}
		return rgba{}, colourOpaque
	}
	for _, f := range opaqueColourFuncs {
		if strings.HasPrefix(s, f) {
			return rgba{}, colourOpaque
		}
	}
	open := strings.IndexByte(s, '(')
	if open <= 0 || s[len(s)-1] != ')' {
		return rgba{}, colourBad
	}
	switch name, args := s[:open], s[open+1:len(s)-1]; name {
	case "rgb", "rgba":
		return rgbFunc(args)
	case "hsl", "hsla":
		return hslFunc(args)
	case "color":
		return rgba{}, spaceFunc(args)
	}
	return rgba{}, colourBad
}

// readColour reads the colour at the start of v, one of the two in a light-dark() or that
// function itself. rest is what comes after it.
func readColour(v string) (rest string, ok bool) {
	if strings.HasPrefix(v, "light-dark(") {
		return readLightDark(v, readColour)
	}
	end := argEnd(v)
	word := cssTrim(v[:end])
	_, kind := parseColour(word)
	return v[end:], word == "currentcolor" || kind == colourValue || kind == colourOpaque
}

var colourSpaces = words("srgb srgb-linear display-p3 display-p3-linear a98-rgb prophoto-rgb rec2020 xyz xyz-d50 xyz-d65")

// spaceFunc reads color(): a colour space and three numbers or percentages in it, and the
// alpha after a slash. It does not work the colour out.
func spaceFunc(args string) colourKind {
	halves := strings.Split(args, "/")
	f := cssWords(halves[0], "")
	bad := func(v string) bool { return v != "none" && !isShare(v) }
	switch {
	case len(f) > 1 && f[0] == "from":
		return colourOpaque
	case len(f) != 4 || len(halves) > 2 || !colourSpaces[f[0]] || slices.ContainsFunc(f[1:], bad),
		len(halves) == 2 && bad(cssTrim(halves[1])):
		return colourBad
	}
	return colourOpaque
}

func hexColour(h string) (rgba, bool) {
	for i := 0; i < len(h); i++ {
		if hexVal(h[i]) < 0 {
			return rgba{}, false
		}
	}
	d := func(i int) float64 { return float64(hexVal(h[i])) }
	switch len(h) {
	case 3, 4:
		c := rgba{d(0) * 17, d(1) * 17, d(2) * 17, 1}
		if len(h) == 4 {
			c.a = d(3) * 17 / 255
		}
		return c, true
	case 6, 8:
		c := rgba{d(0)*16 + d(1), d(2)*16 + d(3), d(4)*16 + d(5), 1}
		if len(h) == 8 {
			c.a = (d(6)*16 + d(7)) / 255
		}
		return c, true
	}
	return rgba{}, false
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// colourArgs splits the arguments of a colour into three and the alpha, which can be left out.
// They stand with commas between them, or with spaces and a slash before the alpha. With commas
// none is no value, and the last two of the three are percentages, or in rgb() none of them is.
func colourArgs(args string, hsl bool) ([]string, colourKind) {
	first, alpha, slash := strings.Cut(args, "/")
	f := cssWords(first, "")
	switch {
	case strings.ContainsAny(args, "()") || len(f) > 0 && f[0] == "from":
		return nil, colourOpaque
	case strings.Contains(args, ","):
		f = strings.Split(args, ",")
		for i := range f {
			f[i] = cssTrim(f[i])
		}
		pct := func(i int) bool { return strings.HasSuffix(f[i], "%") }
		if len(f) != 3 && len(f) != 4 || slices.Contains(f, "none") || pct(1) != pct(2) || pct(1) != (hsl || pct(0)) {
			return nil, colourBad
		}
		return f, colourValue
	case slash:
		f = append(f, cssTrim(alpha))
	}
	if len(f) != 3 && !slash || len(f) != 4 && slash {
		return nil, colourBad
	}
	return f, colourValue
}

// channel reads a number or a percentage. full is the value of 100%.
func channel(s string, full float64) (float64, bool) {
	if s == "none" {
		return 0, true
	}
	pct := strings.HasSuffix(s, "%")
	v, ok := cssNumber(strings.TrimSuffix(s, "%"))
	if !ok {
		return 0, false
	}
	if pct {
		v = v / 100 * full
	}
	return math.Max(0, math.Min(full, v)), true
}

func rgbFunc(args string) (rgba, colourKind) {
	f, kind := colourArgs(args, false)
	if kind != colourValue {
		return rgba{}, kind
	}
	c := rgba{a: 1}
	for i, dst := range []*float64{&c.r, &c.g, &c.b} {
		v, ok := channel(f[i], 255)
		if !ok {
			return rgba{}, colourBad
		}
		*dst = v
	}
	if len(f) == 4 {
		a, ok := channel(f[3], 1)
		if !ok {
			return rgba{}, colourBad
		}
		c.a = a
	}
	return c, colourValue
}

func hslFunc(args string) (rgba, colourKind) {
	f, kind := colourArgs(args, true)
	if kind != colourValue {
		return rgba{}, kind
	}
	h, ok := angle(f[0])
	s, ok2 := channel(strings.TrimSuffix(f[1], "%"), 100)
	l, ok3 := channel(strings.TrimSuffix(f[2], "%"), 100)
	if !ok || !ok2 || !ok3 {
		return rgba{}, colourBad
	}
	a := 1.0
	if len(f) == 4 {
		if a, ok = channel(f[3], 1); !ok {
			return rgba{}, colourBad
		}
	}
	h = math.Mod(math.Mod(h, 360)+360, 360)
	s, l = s/100, l/100
	part := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		return (l - s*math.Min(l, 1-l)*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))) * 255
	}
	return rgba{part(0), part(8), part(4), a}, colourValue
}

// mostTurn is the greatest angle a browser counts with, in degrees. It is a number of whole
// turns, so one that is greater turns nothing.
const mostTurn = 2867080569122160

// angle reads an angle in degrees.
func angle(s string) (float64, bool) {
	scale := 1.0
	switch {
	case s == "none":
		return 0, true
	case strings.HasSuffix(s, "deg"):
		s = s[:len(s)-3]
	case strings.HasSuffix(s, "grad"):
		s, scale = s[:len(s)-4], 0.9
	case strings.HasSuffix(s, "rad"):
		s, scale = s[:len(s)-3], 180/math.Pi
	case strings.HasSuffix(s, "turn"):
		s, scale = s[:len(s)-4], 360
	}
	v, ok := cssNumber(s)
	if v *= scale; math.Abs(v) > mostTurn {
		v = 0
	}
	return v, ok
}

// legacyColour reads the colour of an HTML attribute such as bgcolor, the way a browser does.
func legacyColour(s string) (rgba, bool) {
	s = strings.Trim(s, " \t\n\f\r")
	l := asciiLower(s)
	if s == "" || l == "transparent" {
		return rgba{}, false
	}
	if v, ok := namedColours[l]; ok {
		return rgba{float64(v >> 16), float64(v >> 8 & 0xFF), float64(v & 0xFF), 1}, true
	}
	if len(s) == 4 && s[0] == '#' {
		if c, ok := hexColour(s[1:]); ok {
			return c, true
		}
	}
	var d []byte
	for _, r := range s {
		switch {
		case r > 0xFFFF:
			d = append(d, '0', '0')
		case r < 0x80 && hexVal(byte(r)) >= 0:
			d = append(d, byte(r))
		default:
			d = append(d, '0')
		}
		if len(d) >= 128 {
			d = d[:128]
			break
		}
	}
	if s[0] == '#' {
		d = d[1:]
	}
	for len(d) == 0 || len(d)%3 != 0 {
		d = append(d, '0')
	}
	n := len(d) / 3
	part := [3][]byte{d[:n], d[n : 2*n], d[2*n:]}
	if n > 8 {
		for i := range part {
			part[i] = part[i][n-8:]
		}
		n = 8
	}
	for n > 2 && part[0][0] == '0' && part[1][0] == '0' && part[2][0] == '0' {
		for i := range part {
			part[i] = part[i][1:]
		}
		n--
	}
	var v [3]float64
	for i := range part {
		p := part[i]
		if n > 2 {
			p = p[:2]
		}
		for _, c := range p {
			v[i] = v[i]*16 + float64(hexVal(c))
		}
	}
	return rgba{v[0], v[1], v[2], 1}, true
}

// over is the colour seen when top is painted on an opaque bottom.
func over(top, bottom rgba) rgba {
	return rgba{
		top.r*top.a + bottom.r*(1-top.a),
		top.g*top.a + bottom.g*(1-top.a),
		top.b*top.a + bottom.b*(1-top.a),
		1,
	}
}

func luminance(c rgba) float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.r) + 0.7152*lin(c.g) + 0.0722*lin(c.b)
}

// contrast is the WCAG contrast ratio of two opaque colours, from 1 to 21.
func contrast(a, b rgba) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// systemColours are the CSS system colours in a light theme. A negative value is a system
// colour with no fixed value here.
var systemColours = map[string]int{
	"canvas": 0xFFFFFF, "window": 0xFFFFFF, "field": 0xFFFFFF, "menu": 0xFFFFFF, "buttonface": 0xF0F0F0,
	"threedface": 0xF0F0F0, "infobackground": 0xFFFFE1, "highlighttext": 0xFFFFFF, "selecteditemtext": 0xFFFFFF,
	"canvastext": 0, "windowtext": 0, "fieldtext": 0, "buttontext": 0, "menutext": 0, "captiontext": 0,
	"infotext": 0, "marktext": 0, "linktext": 0x0000EE, "visitedtext": 0x551A8B, "activetext": 0xFF0000,
	"graytext": 0x6D6D6D, "mark": 0xFFFF00, "highlight": 0x0078D7, "selecteditem": 0x0078D7,
	"accentcolor": -1, "accentcolortext": -1, "activeborder": -1, "activecaption": -1, "appworkspace": -1,
	"background": -1, "buttonborder": -1, "buttonhighlight": -1, "buttonshadow": -1, "inactiveborder": -1,
	"inactivecaption": -1, "inactivecaptiontext": -1, "scrollbar": -1, "threeddarkshadow": -1,
	"threedhighlight": -1, "threedlightshadow": -1, "threedshadow": -1, "windowframe": -1,
}

// darkColours are the ones that are different in a dark theme.
var darkColours = map[string]int{
	"canvas": 0x181818, "window": 0x181818, "field": 0x3B3B3B, "menu": 0x3B3B3B, "buttonface": 0x6B6B6B,
	"threedface": 0x6B6B6B, "canvastext": 0xFFFFFF, "windowtext": 0xFFFFFF, "fieldtext": 0xFFFFFF,
	"buttontext": 0xFFFFFF, "menutext": 0xFFFFFF, "captiontext": 0xFFFFFF, "linktext": 0x9E9EFF,
	"visitedtext": 0xD0ADF0, "activetext": 0xFF9E9E, "graytext": 0x808080,
}

// parse reads a colour of an element, which can have a dark theme.
func (c *computed) parse(v string) (rgba, colourKind) {
	if c.dark {
		if v, ok := darkColours[v]; ok {
			return rgba{float64(v >> 16), float64(v >> 8 & 0xFF), float64(v & 0xFF), 1}, colourValue
		}
	}
	return parseColour(v)
}

// namedColours is the full table of CSS colour names. A name not in it is not a colour.
var namedColours = map[string]int{
	"aliceblue": 0xF0F8FF, "antiquewhite": 0xFAEBD7, "aqua": 0x00FFFF, "aquamarine": 0x7FFFD4,
	"azure": 0xF0FFFF, "beige": 0xF5F5DC, "bisque": 0xFFE4C4, "black": 0x000000,
	"blanchedalmond": 0xFFEBCD, "blue": 0x0000FF, "blueviolet": 0x8A2BE2, "brown": 0xA52A2A,
	"burlywood": 0xDEB887, "cadetblue": 0x5F9EA0, "chartreuse": 0x7FFF00, "chocolate": 0xD2691E,
	"coral": 0xFF7F50, "cornflowerblue": 0x6495ED, "cornsilk": 0xFFF8DC, "crimson": 0xDC143C,
	"cyan": 0x00FFFF, "darkblue": 0x00008B, "darkcyan": 0x008B8B, "darkgoldenrod": 0xB8860B,
	"darkgray": 0xA9A9A9, "darkgreen": 0x006400, "darkgrey": 0xA9A9A9, "darkkhaki": 0xBDB76B,
	"darkmagenta": 0x8B008B, "darkolivegreen": 0x556B2F, "darkorange": 0xFF8C00, "darkorchid": 0x9932CC,
	"darkred": 0x8B0000, "darksalmon": 0xE9967A, "darkseagreen": 0x8FBC8F, "darkslateblue": 0x483D8B,
	"darkslategray": 0x2F4F4F, "darkslategrey": 0x2F4F4F, "darkturquoise": 0x00CED1, "darkviolet": 0x9400D3,
	"deeppink": 0xFF1493, "deepskyblue": 0x00BFFF, "dimgray": 0x696969, "dimgrey": 0x696969,
	"dodgerblue": 0x1E90FF, "firebrick": 0xB22222, "floralwhite": 0xFFFAF0, "forestgreen": 0x228B22,
	"fuchsia": 0xFF00FF, "gainsboro": 0xDCDCDC, "ghostwhite": 0xF8F8FF, "gold": 0xFFD700,
	"goldenrod": 0xDAA520, "gray": 0x808080, "green": 0x008000, "greenyellow": 0xADFF2F,
	"grey": 0x808080, "honeydew": 0xF0FFF0, "hotpink": 0xFF69B4, "indianred": 0xCD5C5C,
	"indigo": 0x4B0082, "ivory": 0xFFFFF0, "khaki": 0xF0E68C, "lavender": 0xE6E6FA,
	"lavenderblush": 0xFFF0F5, "lawngreen": 0x7CFC00, "lemonchiffon": 0xFFFACD, "lightblue": 0xADD8E6,
	"lightcoral": 0xF08080, "lightcyan": 0xE0FFFF, "lightgoldenrodyellow": 0xFAFAD2, "lightgray": 0xD3D3D3,
	"lightgreen": 0x90EE90, "lightgrey": 0xD3D3D3, "lightpink": 0xFFB6C1, "lightsalmon": 0xFFA07A,
	"lightseagreen": 0x20B2AA, "lightskyblue": 0x87CEFA, "lightslategray": 0x778899, "lightslategrey": 0x778899,
	"lightsteelblue": 0xB0C4DE, "lightyellow": 0xFFFFE0, "lime": 0x00FF00, "limegreen": 0x32CD32,
	"linen": 0xFAF0E6, "magenta": 0xFF00FF, "maroon": 0x800000, "mediumaquamarine": 0x66CDAA,
	"mediumblue": 0x0000CD, "mediumorchid": 0xBA55D3, "mediumpurple": 0x9370DB, "mediumseagreen": 0x3CB371,
	"mediumslateblue": 0x7B68EE, "mediumspringgreen": 0x00FA9A, "mediumturquoise": 0x48D1CC,
	"mediumvioletred": 0xC71585, "midnightblue": 0x191970, "mintcream": 0xF5FFFA, "mistyrose": 0xFFE4E1,
	"moccasin": 0xFFE4B5, "navajowhite": 0xFFDEAD, "navy": 0x000080, "oldlace": 0xFDF5E6,
	"olive": 0x808000, "olivedrab": 0x6B8E23, "orange": 0xFFA500, "orangered": 0xFF4500,
	"orchid": 0xDA70D6, "palegoldenrod": 0xEEE8AA, "palegreen": 0x98FB98, "paleturquoise": 0xAFEEEE,
	"palevioletred": 0xDB7093, "papayawhip": 0xFFEFD5, "peachpuff": 0xFFDAB9, "peru": 0xCD853F,
	"pink": 0xFFC0CB, "plum": 0xDDA0DD, "powderblue": 0xB0E0E6, "purple": 0x800080,
	"rebeccapurple": 0x663399, "red": 0xFF0000, "rosybrown": 0xBC8F8F, "royalblue": 0x4169E1,
	"saddlebrown": 0x8B4513, "salmon": 0xFA8072, "sandybrown": 0xF4A460, "seagreen": 0x2E8B57,
	"seashell": 0xFFF5EE, "sienna": 0xA0522D, "silver": 0xC0C0C0, "skyblue": 0x87CEEB,
	"slateblue": 0x6A5ACD, "slategray": 0x708090, "slategrey": 0x708090, "snow": 0xFFFAFA,
	"springgreen": 0x00FF7F, "steelblue": 0x4682B4, "tan": 0xD2B48C, "teal": 0x008080,
	"thistle": 0xD8BFD8, "tomato": 0xFF6347, "turquoise": 0x40E0D0, "violet": 0xEE82EE,
	"wheat": 0xF5DEB3, "white": 0xFFFFFF, "whitesmoke": 0xF5F5F5, "yellow": 0xFFFF00,
	"yellowgreen": 0x9ACD32,
}

// behind is what a person sees through an element with an opacity: its share of each colour, at
// the least and at the most. An opacity makes the background of the element lighter or darker too,
// and not only its text.
type behind struct {
	lo, hi  rgba // without an alpha
	unknown bool
}

// through is the opacity of an element in p that has the opacity share itself, and what is seen
// through it. alpha and b are those of p.
func through(p *computed, alpha float64, b behind, share float64) (float64, behind) {
	if share >= 1 {
		return alpha, b
	}
	part := alpha * (1 - share)
	add := func(c rgba) rgba { return rgba{c.r + part*p.bg.r, c.g + part*p.bg.g, c.b + part*p.bg.b, 0} }
	return alpha * share, behind{add(b.lo), add(b.hi), b.unknown || !p.bgKnown}
}

// lower is the lower one of two opacities, and what is seen through an element with it.
func lower(alpha float64, b behind, other float64, o behind) (float64, behind) {
	switch {
	case other < alpha:
		return other, o
	case other == alpha:
		return alpha, b.join(o)
	}
	return alpha, b
}

// join is what is seen when it can be b or o.
func (b behind) join(o behind) behind {
	switch {
	case o.unknown:
		return b
	case b.unknown:
		return o
	}
	return behind{
		rgba{min(b.lo.r, o.lo.r), min(b.lo.g, o.lo.g), min(b.lo.b, o.lo.b), 0},
		rgba{max(b.hi.r, o.hi.r), max(b.hi.g, o.hi.g), max(b.hi.b, o.hi.b), 0}, false,
	}
}

// hides reports whether ink on bg cannot be read in an element with this opacity.
func (b behind) hides(ink, bg rgba, sway sway, alpha float64) bool {
	if b.unknown || alpha >= 1 {
		return false
	}
	for _, under := range [...]rgba{b.lo, b.hi} {
		seen := func(c rgba) rgba { return rgba{c.r*alpha + under.r, c.g*alpha + under.g, c.b*alpha + under.b, 1} }
		// How light a colour is does not say which colour it is. A grey stays the lightest of those
		// that are as light, and a mix of colours at full strength gets the darkest.
		grey := func(l float64) float64 {
			v := l * 12.92
			if v > 0.04045 {
				v = 1.055*math.Pow(l, 1/2.4) - 0.055
			}
			return luminance(seen(rgba{v * 255, v * 255, v * 255, 1}))
		}
		pale := func(g glow) glow {
			if !g.on {
				return g
			}
			black, white := luminance(seen(rgba{})), luminance(seen(rgba{255, 255, 255, 1}))
			return glow{black + g.lo*(white-black), grey(g.hi), true}
		}
		shown := sway
		shown.text, shown.ground = pale(sway.text), pale(sway.ground)
		if shown.hides(seen(over(ink, bg)), seen(bg)) {
			return true
		}
	}
	return false
}
