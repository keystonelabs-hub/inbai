// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// The desktop view: a screen 1024px wide and 768px high, with a light colour scheme and a
// mouse. The text of a message is the text of this view. A message whose style asks about
// the screen is also read in the other views that make a difference, and text that is not
// shown in all of them is dropped. See Parts.
const (
	screenWidth  = 1024
	screenHeight = 768
)

const (
	// maxViews is how many views one message is read in. A message that needs more is not
	// read, like one whose style is too big.
	maxViews = 128
	// maxCombinations is how many combinations of screen values are looked at to find them.
	maxCombinations = 1 << 14
)

// axis is one thing a media query asks about.
type axis uint8

const (
	axWidth axis = iota
	axHeight
	axDeviceWidth
	axDeviceHeight
	axRatio // device pixels in one pixel
	// The axes below are 0 or 1.
	axPortrait
	axDark
	axStill // the person asked for less motion
	axTouch // no mouse
	axForced
	axScheme // the mail app follows color-scheme. No media query asks about it.
	axSheets // the mail app uses style sheets at an address. The same.
	axPolicy // the mail app follows a policy in the message for its style. The same.
	axes
)

// view fixes everything a media query can ask about.
type view [axes]float64

var desktop = view{axWidth: screenWidth, axHeight: screenHeight, axDeviceWidth: screenWidth, axDeviceHeight: screenHeight, axRatio: 1}

// axisRange is what real screens have. A rule for a screen outside it never applies.
var axisRange = [axes][2]float64{
	axWidth: {200, 4000}, axHeight: {100, 100000}, axDeviceWidth: {200, 8000}, axDeviceHeight: {200, 8000}, axRatio: {1, 4},
	axPortrait: {0, 1}, axDark: {0, 1}, axStill: {0, 1}, axTouch: {0, 1}, axForced: {0, 1}, axScheme: {0, 1},
	axSheets: {0, 1}, axPolicy: {0, 1},
}

// mediaTest is true when the value on an axis is from lo to hi.
type mediaTest struct {
	by     axis
	lo, hi float64
}

// mediaQuery is true when base is and every test is.
type mediaQuery struct {
	negate bool
	base   tri
	tests  []mediaTest
}

// condition is what the rules of one block depend on: the conditions around it, and a
// media query list or an answer that is the same in every view.
type condition struct {
	parent int
	fixed  tri
	list   []mediaQuery // fixed holds when it is empty
}

// always is the condition of a rule outside every condition.
const always = 0

func (c *condition) in(v *view, parent tri) tri {
	out := c.fixed
	if len(c.list) > 0 {
		out = no
		for i := range c.list {
			out = max(out, c.list[i].in(v))
		}
	}
	return min(parent, out)
}

func (q *mediaQuery) in(v *view) tri {
	if q.base == maybe && q.negate {
		return maybe
	}
	out := q.base
	for _, t := range q.tests {
		out = min(out, is(t.lo <= v[t.by] && v[t.by] <= t.hi))
	}
	if q.negate {
		out = yes - out
	}
	return out
}

// never is true when no view makes the query true.
func (q *mediaQuery) never() bool {
	return (q.base == no && !q.negate) || (q.base == yes && q.negate && len(q.tests) == 0)
}

// media returns the condition of a block with this media query list inside parent. ok is
// false when it never applies.
func (sh *sheet) media(parent int, params string) (cond int, ok bool) {
	params = asciiLower(cssTrim(spaced(params)))
	if params == "" {
		return parent, true
	}
	key := strconv.Itoa(parent) + " " + params
	if at, known := sh.known[key]; known {
		return at, at >= 0
	}
	var list []mediaQuery
	for _, s := range splitTop(params, isComma) {
		if q := parseMediaQuery(s); !q.never() {
			list = append(list, q)
		}
	}
	if len(list) == 0 {
		sh.known[key] = -1
		return 0, false
	}
	sh.known[key] = len(sh.conds)
	sh.conds = append(sh.conds, condition{parent: parent, list: list})
	return sh.known[key], true
}

// asks is what the style of a message asks about apart from its media queries. An
// attribute can ask it as well as a rule.
type asks struct {
	width, height bool // the size of the window, in a length
	grows         bool // a side of a shape goes with the window
	both          bool // one length depends on the two
	joins         bool // two lengths can hide text together: see add
	spaces        bool // a space or an offset grows with a box, which can grow with the window
	dark          bool // color-scheme allows a dark page
	darkOnly      bool // color-scheme allows no light one
	shapes        bool // an element has a shape, which can be one in a line
}

// windowWidths and windowHeights are what a message whose lengths depend on the window is read in, next to
// the least and the greatest that a rule applies to.
var windowWidths, windowHeights = []float64{320, 390, 768, 1440, 1920}, []float64{560, 1200}

// asksWindow is true when a value has a length that is a part of the window.
func asksWindow(v string) bool { return hasUnit(v, windowUnits) }

// hasUnit is true when a number in v has one of these units.
func hasUnit(v string, of map[string]bool) bool {
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			continue
		}
		end := i + 1
		for end < len(v) && v[end] >= 'a' && v[end] <= 'z' {
			end++
		}
		if _, ok := of[v[i+1:end]]; ok {
			return true
		}
		i = end - 1
	}
	return false
}

// add notes what a declaration asks about.
func (a *asks) add(d decl) {
	if d.p == pScheme {
		dark, light := schemes(d.v)
		a.dark, a.darkOnly = a.dark || dark, a.darkOnly || (dark && !light)
		return
	}
	// In a box that clips, text is cut off by where the lengths before it put it.
	switch d.p {
	case pOverflowX, pOverflowY, pTallX, pTallY:
		a.joins = a.joins || clipping(d.v)
	case pContain, pContentVisibility:
		a.joins = true
	case pClip, pClipPath:
		a.shapes = a.shapes || d.p == pClipPath && d.v != "none"
		if d.v != "auto" && d.v != "none" {
			a.joins, a.grows = true, a.grows || shapeGrows(d.v)
		}
	case pLeft, pRight, pLeftRTL, pRightRTL:
		// Where it puts a box on the page depends on how wide the window is.
		a.width = a.width || d.v == opaqueValue || offsets(d.v)
	}
	if asksWindow(d.v) {
		width, height := strings.Contains(d.v, "%"), false
		for unit, bars := range windowUnits {
			if strings.Contains(d.v, unit) {
				_, byW, byH := desktopWindow.part(unit)
				// The bars of a browser are there on a phone.
				width, height = width || byW > 0 || bars, height || byH > 0
			}
		}
		a.width, a.height, a.both = a.width || width, a.height || height, a.both || (width && height)
		// Other lengths are a part of a font size, and a percentage is a part of a width.
		switch d.p {
		case pFontSize:
			a.joins = true
		case pWidth, pMaxWidth, pMinWidth, pPadLeft, pPadRight, pMarginLeft, pMarginRight:
			a.joins = a.joins || height
		}
		return
	}
	// A percentage is a part of the window too, when no box around it has a width. It
	// matters when math makes it grow in another way than the window does, and when a box
	// that clips does not grow with it: see fits.
	if a.width || !strings.Contains(d.v, "%") {
		return
	}
	if !strings.Contains(d.v, "(") {
		switch d.p {
		case pMarginTop, pMarginBottom, pPadTop, pPadBottom:
			l, ok := evalLength(d.v, lenCtx{pct: 100})
			a.spaces = a.spaces || (ok && l.v != 0)
		}
		return
	}
	var at [3]float64
	for i, w := range []float64{320, screenWidth, 1920} {
		l, ok := evalLength(d.v, lenCtx{16, w, 16, nil})
		if !ok {
			a.width = d.p == pTransform || d.p == pTransformMoz || d.p == pTranslate
			return
		}
		at[i] = l.v
	}
	switch d.p {
	case pWidth, pMaxWidth, pMinWidth:
		a.width = at[0] < at[1]*0.2 || at[2] < at[1]*0.9
	case pLeft, pRight, pMarginLeft, pMarginRight, pMarginTop, pMarginBottom, pPadLeft, pPadRight, pPadTop, pPadBottom,
		pTextIndent, pTranslate, pGapX, pGapY:
		a.width = max(math.Abs(at[0]), math.Abs(at[1]), math.Abs(at[2])) > 100
		a.spaces = a.spaces || at[0] != at[1] || at[1] != at[2]
	}
}

// fits is called after the last add. In a box that clips, a space of any size can put text
// past the edge, in a wide window or in a narrow one.
func (a *asks) fits() { a.width = a.width || (a.spaces && a.joins) }

// schemes reads the value of color-scheme.
func schemes(v string) (dark, light bool) {
	if v == opaqueValue {
		return true, false
	}
	for _, w := range cssFields(asciiLower(v)) {
		dark, light = dark || w == "dark", light || w == "light"
	}
	return dark, light
}

// screen is one view a message is read in.
type screen struct {
	state  []tri // for each condition in the sheet, whether it holds
	win    window
	scheme bool // color-scheme is followed
	dark   bool // the person asked for a dark theme
}

// group is the views in which the same rules apply.
type group struct {
	screen
	desktop bool
	corner  [4]window // the least and the greatest windows in it
	score   [4]float64
}

// views lists the views the message must be read in, the desktop view first. Two views in
// which the same rules apply are one, unless a length depends on the window. ok is false
// when there are too many. steps pays for the work.
//
// One length never goes both up and down as the window grows: see length.turns. So text
// that one length hides is hidden in the least or in the greatest window of a group. All
// four corners are needed when that length depends on both sides of the window, and when
// one length depends on the width, another on the height, and the two can hide text
// together: see asks.joins. Two lengths can also hide text only at some window in between:
// the size of a box that clips and a length in it, or a font size and a length in em. That
// is seen from how fast they move: see rates, window.dip, flow.unsure and computed.rateOf,
// which take the windows of a group to lie between its corners. What follows from a size
// that is not worked out here, such as where a line wraps, is missed.
func (sh *sheet) views(ask asks, steps *int) (out []screen, ok bool) {
	used := make([]bool, len(sh.conds))
	for _, r := range sh.inUse {
		used[r.cond] = true
	}
	// Only the breakpoints that a rule in use depends on matter.
	depends := append([]bool(nil), used...)
	for i := len(depends) - 1; i > 0; i-- {
		if depends[i] {
			depends[sh.conds[i].parent] = true
		}
	}
	values := [axes][]float64{}
	for by := range values {
		values[by] = []float64{desktop[by]}
	}
	seen := map[mediaTest]bool{}
	add := func(by axis, v float64) {
		if key := (mediaTest{by, v, v}); axisRange[by][0] <= v && v <= axisRange[by][1] && v != desktop[by] && !seen[key] {
			seen[key] = true
			values[by] = append(values[by], v)
		}
	}
	tests := 1 + len(sh.conds)/16
	for i, c := range sh.conds {
		if !depends[i] {
			continue
		}
		tests++
		for _, q := range c.list {
			if len(q.tests) == 0 {
				tests++
			}
			for _, t := range q.tests {
				tests++
				// A test changes at its two ends. The first value of each stretch between two
				// changes stands for all of it.
				add(t.by, axisRange[t.by][0])
				if t.by == axRatio {
					add(t.by, t.lo)
					add(t.by, math.Nextafter(t.hi, math.Inf(1)))
					continue
				}
				add(t.by, math.Ceil(t.lo))
				add(t.by, math.Floor(t.hi)+1)
				if (t.by == axWidth && ask.width) || (t.by == axHeight && ask.height) {
					add(t.by, math.Ceil(t.lo)-1)
					add(t.by, math.Floor(t.hi))
				}
			}
		}
	}
	if ask.width {
		for _, v := range windowWidths {
			add(axWidth, v)
		}
	}
	if ask.height {
		for _, v := range windowHeights {
			add(axHeight, v)
		}
	}
	if ask.dark {
		add(axDark, 1)
		add(axScheme, 1)
	}
	all := 1
	for _, v := range values {
		if all *= len(v); all > maxCombinations {
			return nil, false
		}
	}
	if *steps -= all * tests; *steps < 0 {
		return nil, false
	}

	same := map[string]*group{}
	var groups []*group
	for i := range all {
		v, at := view{}, i
		for by, vals := range values {
			v[by] = vals[at%len(vals)]
			at /= len(vals)
		}
		if len(values[axWidth]) > 1 {
			v[axDeviceWidth] = max(v[axDeviceWidth], v[axWidth]) // a window is not wider than its screen
		}
		state := make([]tri, len(sh.conds))
		state[always] = yes
		key := make([]byte, 0, len(state)+1)
		for j := 1; j < len(state); j++ {
			if depends[j] {
				state[j] = sh.conds[j].in(&v, state[sh.conds[j].parent])
			}
			if used[j] {
				key = append(key, byte(state[j]))
			}
		}
		scheme, dark := v[axScheme] == 1 && (v[axDark] == 1 || ask.darkOnly), v[axScheme] == 1 && v[axDark] == 1
		key = append(key, byte(is(scheme)+is(dark)/2))
		g := same[string(key)]
		if g == nil {
			g = &group{screen: screen{state: state, win: desktopWindow, scheme: scheme, dark: dark}, desktop: i == 0}
			same[string(key)] = g
			if groups = append(groups, g); len(groups) > maxViews {
				return nil, false
			}
		}
		g.add(&v, ask)
	}
	for _, g := range groups {
		wins := []window{g.win}
		if (ask.width || ask.height) && !g.desktop {
			wins = nil
		}
		if ask.width || ask.height {
			wins = append(wins, g.corner[0], g.corner[3])
			if ask.both || (ask.width && ask.height && ask.joins) {
				wins = append(wins, g.corner[1], g.corner[2])
			}
		}
		var span [2]float64
		for _, c := range g.corner {
			span[0], span[1] = max(span[0], c.w-g.corner[0].w), max(span[1], c.h-g.corner[0].h)
		}
		for i, win := range wins {
			if !slices.Contains(wins[:i], win) {
				g.win = win
				g.win.span = span
				out = append(out, g.screen)
			}
		}
		if len(out) > maxViews {
			return nil, false
		}
	}
	return out, true
}

// add keeps the window of v when it is the least or the greatest in the group.
func (g *group) add(v *view, ask asks) {
	if !ask.width && !ask.height {
		return
	}
	win := desktopWindow
	if ask.width {
		win.w = v[axWidth]
	}
	if ask.height {
		win.h = v[axHeight]
	}
	if win.w < 600 {
		win.bars = 0.88
	}
	out := func(v float64, list []float64) float64 { return max(list[0]-v, v-list[len(list)-1], 0) }
	// A window no person has stands for the group only when it has no other.
	odd := 1e6 * (out(win.w, windowWidths) + out(win.h, windowHeights))
	for i := range g.corner {
		score := win.w*float64(i&1*2-1) + win.h*float64(i&2-1) - odd
		if g.corner[i] == (window{}) || score > g.score[i] {
			g.corner[i], g.score[i] = win, score
		}
	}
}

var printMedia = words("print speech tty tv projection handheld braille embossed aural")

func parseMediaQuery(s string) (q mediaQuery) {
	if strings.Contains(s, `\`) {
		return mediaQuery{base: maybe} // any word in it can be written with an escape
	}
	f := cssWords(s, "")
	if len(f) > 0 && (f[0] == "not" || f[0] == "only") {
		q.negate, f = f[0] == "not", f[1:]
	}
	if len(f) > 2 && (f[0] == "all" || f[0] == "screen") && slices.Contains(f, "not") {
		return mediaQuery{base: maybe}
	}
	if len(f) == 0 || len(f)%2 == 0 {
		return mediaQuery{base: no}
	}
	q.base = yes
	for i, w := range f {
		switch {
		case i%2 == 1:
			if w != "and" {
				return mediaQuery{base: maybe}
			}
		case w[0] == '(':
			tests, base := mediaFeature(w)
			q.tests = append(q.tests, tests...)
			q.base = min(q.base, base)
		case i == 0 && (w == "all" || w == "screen"):
		case i > 0 && printMedia[w]: // no screen, with or without "not"
			return mediaQuery{base: no}
		case printMedia[w]:
			q.base = no
		default:
			return mediaQuery{base: maybe}
		}
	}
	return q
}

func is(ok bool) tri {
	if ok {
		return yes
	}
	return no
}

// sizeAxes are the features with a size or a number.
var sizeAxes = map[string]axis{
	"width": axWidth, "height": axHeight, "device-width": axDeviceWidth, "device-height": axDeviceHeight,
	"resolution": axRatio, "-webkit-device-pixel-ratio": axRatio, "device-pixel-ratio": axRatio,
}

// wordAxes are the features with a word: the axis, and the value the word stands for.
var wordAxes = map[string]mediaTest{
	"orientation: landscape": is01(axPortrait, 0), "orientation: portrait": is01(axPortrait, 1),
	"prefers-color-scheme: light": is01(axDark, 0), "prefers-color-scheme: dark": is01(axDark, 1),
	"prefers-reduced-motion: no-preference": is01(axStill, 0), "prefers-reduced-motion: reduce": is01(axStill, 1),
	"prefers-reduced-motion": is01(axStill, 1),
	"forced-colors: none":    is01(axForced, 0), "forced-colors: active": is01(axForced, 1), "forced-colors": is01(axForced, 1),
	"hover: hover": is01(axTouch, 0), "hover: none": is01(axTouch, 1), "hover": is01(axTouch, 0),
	"pointer: fine": is01(axTouch, 0), "pointer: coarse": is01(axTouch, 1),
}

func is01(by axis, v float64) mediaTest { return mediaTest{by, v, v} }

// mediaFeature reads one feature in brackets. base is maybe for one this package does not
// know, and no for one that is false on every screen.
func mediaFeature(w string) (tests []mediaTest, base tri) {
	if w[len(w)-1] != ')' {
		return nil, maybe
	}
	in := cssTrim(w[1 : len(w)-1])
	if strings.ContainsAny(in, "<>=") {
		return mediaRange(in)
	}
	name, val, valued := strings.Cut(in, ":")
	name, val = cssTrim(name), cssTrim(val)
	if !valued {
		switch name {
		case "color", "width", "height", "device-width", "device-height", "pointer", "any-pointer", "prefers-color-scheme":
			return nil, yes
		case "monochrome":
			return nil, no
		}
		if t, ok := wordAxes[strings.TrimPrefix(name, "any-")]; ok {
			return []mediaTest{t}, yes
		}
		return nil, maybe
	}
	if t, ok := wordAxes[strings.TrimPrefix(name, "any-")+": "+val]; ok {
		return []mediaTest{t}, yes
	}
	t := mediaTest{lo: math.Inf(-1), hi: math.Inf(1)}
	atLeast, atMost := false, false
	for _, prefix := range []string{"", "-webkit-", "-moz-", "-o-"} {
		if rest, ok := strings.CutPrefix(name, prefix+"min-"); ok {
			name, atLeast = rest, true
			break
		}
		// Firefox had min--moz-device-pixel-ratio.
		if rest, ok := strings.CutPrefix(name, prefix+"max-"); ok {
			name, atMost = rest, true
			break
		}
	}
	by, ok := sizeAxes[strings.TrimPrefix(name, "-moz-")]
	v, valid := mediaValue(by, val)
	if !ok || !valid {
		return nil, maybe
	}
	if !atMost {
		t.lo = v
	}
	if !atLeast {
		t.hi = v
	}
	t.by = by
	return []mediaTest{t}, yes
}

// mediaRange reads a feature like width<600px or 400px<=width<=700px.
func mediaRange(in string) ([]mediaTest, tri) {
	var parts, ops []string
	for {
		i := strings.IndexAny(in, "<>=")
		if i < 0 {
			parts = append(parts, cssTrim(in))
			break
		}
		n := 1
		if in[i] != '=' && i+1 < len(in) && in[i+1] == '=' {
			n = 2
		}
		parts, ops = append(parts, cssTrim(in[:i])), append(ops, in[i:i+n])
		in = in[i+n:]
	}
	var tests []mediaTest
	for i, op := range ops {
		left, right := parts[i], parts[i+1]
		by, named := sizeAxes[left]
		if !named {
			// Turn it round, so that the name comes first.
			if by, named = sizeAxes[right]; !named {
				return nil, maybe
			}
			right = left
			op = strings.NewReplacer("<", ">", ">", "<").Replace(op)
		}
		v, ok := mediaValue(by, right)
		if !ok {
			return nil, maybe
		}
		t := mediaTest{by, math.Inf(-1), math.Inf(1)}
		switch op {
		case "<":
			t.hi = math.Nextafter(v, math.Inf(-1))
		case "<=":
			t.hi = v
		case ">":
			t.lo = math.Nextafter(v, math.Inf(1))
		case ">=":
			t.lo = v
		default:
			t.lo, t.hi = v, v
		}
		tests = append(tests, t)
	}
	return tests, yes
}

// mediaValue reads a size in pixels, or a resolution or a ratio in device pixels.
func mediaValue(by axis, s string) (float64, bool) {
	scale := 1.0
	if by == axRatio {
		// The longer names come first: dppx ends in x.
		for _, unit := range []struct {
			name string
			per  float64
		}{{"dppx", 1}, {"dpcm", 96 / 2.54}, {"dpi", 96}, {"x", 1}} {
			if rest, ok := strings.CutSuffix(s, unit.name); ok {
				s, scale = rest, 1/unit.per
				break
			}
		}
	}
	v, ok := evalLength(s, lenCtx{16, 0, 16, nil})
	if !ok || v.pct || asksWindow(s) || (by == axRatio && !v.unitless) {
		return 0, false
	}
	return v.v * scale, true
}
