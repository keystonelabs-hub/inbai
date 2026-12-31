// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"
)

// An animation is not run here. What a mail app shows of it is a style that its steps give, so
// each step an element can stay on is read as a rule that may or may not apply. What an
// animation shows for a moment only is not text that is hidden.

const (
	// maxSteady is how many seconds an animation can take, and wait, and still be a short one.
	maxSteady = 10
	// maxRuns is how many times a short one can run.
	maxRuns = 3
	// maxStepsHere is how many steps of animations are tried on one element, maxStepPairs how
	// many pairs of steps from two animations, and maxHeld how many animations that can stay at
	// any step. An element with more is left out, and so is one with steps that give it more than
	// maxAlts other styles. Steps that differ only in how they paint are often one style there.
	maxStepsHere = 32
	maxStepPairs = 64
	maxHeld      = 2
)

// pace says how an animation runs.
type pace uint8

const (
	paceStuck  pace = 1 << iota // it can stay at any step, or it takes very long
	paceTurned                  // it can end somewhere else than on its last step
	paceFills                   // the element keeps the style that the animation ends on
	paceOdd                     // it can give values that are not between those of two steps
)

// oddPace is written for an easing or a composition that is not known here.
const oddPace = "linear()"

var paceWords = map[string]pace{
	"ease": 0, "linear": 0, "ease-in": 0, "ease-out": 0, "ease-in-out": 0, "step-start": 0, "step-end": 0,
	"normal": 0, "running": 0, "none": 0, "backwards": 0, "auto": 0, "replace": 0, "initial": 0,
	"forwards": paceFills, "both": paceFills, "infinite": paceStuck, "paused": paceStuck,
	"reverse": paceTurned, "alternate": paceTurned, "alternate-reverse": paceTurned,
	"add": paceTurned | paceOdd, "accumulate": paceTurned | paceOdd,
}

// paceOf reads what one part of an animation, or of a property that says one thing about it,
// says of how it runs. In an animation, named is true, and a word that is not known is a name.
func paceOf(part string, named bool) (p pace) {
	part, _, _ = strings.Cut(part, "!") // !important
	if isOpaque(part) || strings.Contains(part, `\`) {
		if p = paceStuck; named {
			p |= paceOdd
		}
		return p
	}
	for _, w := range cssWords(asciiLower(part), "") {
		if is, ok := paceWords[w]; ok {
			p |= is
			continue
		}
		num := strings.TrimSuffix(w, "s")
		scale := 1.0
		if v, ok := strings.CutSuffix(num, "m"); ok && num != w {
			num, scale = v, 1e-3
		}
		if n, ok := cssNumber(num); ok {
			switch {
			case num != w && math.Abs(n*scale) > maxSteady, num == w && (n < 0 || n > maxRuns):
				p |= paceStuck
			case num == w && (n == 0 || n != math.Trunc(n)):
				p |= paceTurned
			}
			continue
		}
		switch name, args, call := strings.Cut(w, "("); {
		case call && name == "steps":
		case call && name == "cubic-bezier":
			at := splitTop(strings.TrimSuffix(args, ")"), isComma)
			for i := 1; i < 4; i += 2 {
				if len(at) != 4 {
					return p | paceOdd
				}
				if y, ok := cssNumber(cssTrim(at[i])); !ok || y < 0 || y > 1 {
					p |= paceOdd
				}
			}
		case call:
			p |= paceStuck | paceOdd
		case !named:
			p |= paceStuck
		}
	}
	return p
}

// step is one step of an animation, kept as a rule of its own.
type step struct {
	ruleSel
	last bool // the animation ends on it
	pace pace // what the step itself says of that
}

// stepSel puts a step above the style attribute and below what is !important, as a browser does.
// Of two steps, the one that is given last wins.
var stepSel = &selector{spec: prioInline>>32 + 1}

// keep notes the steps in the body of the @keyframes rule with that name.
func (sh *sheet) keep(name, body string) {
	for i := 0; i < len(body); {
		open, block := preludeEnd(body, i, false)
		if !block {
			return
		}
		if sh.selectors++; sh.selectors > maxSelectors {
			sh.tooBig = true
			return
		}
		end := blockEnd(body, open)
		s := step{last: endsRun(body[i:open])}
		decls := sh.define(parseDecls(body[open+1:end], nil))
		// Some browsers do not read "all" in a step, so it undoes nothing that the step says.
		slices.SortStableFunc(decls, func(a, b decl) int {
			switch {
			case a.reset == b.reset:
				return 0
			case a.reset:
				return -1
			}
			return 1
		})
		r := &rule{part: sh.part}
		for _, d := range decls {
			switch {
			case d.p == pPace:
				for _, part := range splitTop(d.v, isComma) {
					s.pace |= paceOf(part, false) &^ paceStuck
				}
				continue
			case d.p == pMotion, d.important: // neither has any effect in a step
				continue
			}
			r.quirky = r.quirky || d.quirk
			r.decls = append(r.decls, d)
		}
		steps, ok := sh.steps[name]
		if !ok {
			if sh.steps == nil {
				sh.steps = map[string][]step{}
			}
			sh.names = append(sh.names, name)
		}
		// Steps that are the same are one, at the place of the last.
		if at := slices.IndexFunc(steps[:min(len(steps), maxStepsHere)], func(o step) bool {
			return slices.Equal(o.r.decls, r.decls)
		}); at >= 0 {
			s.last, s.pace = s.last || steps[at].last, s.pace|steps[at].pace
			steps = slices.Delete(steps, at, at+1)
		}
		s.ruleSel = ruleSel{r, stepSel}
		sh.steps[name] = append(steps, s)
		sh.inUse = append(sh.inUse, r)
		i = end + 1
	}
}

// endsRun is true when an animation ends on the step with this selector, or can do so.
func endsRun(sel string) bool {
	for _, at := range splitTop(asciiLower(sel), isComma) {
		at = strings.Trim(at, cssSpaces+commentMark)
		n, ok := cssNumber(strings.TrimSuffix(at, "%"))
		if at != "from" && (!ok || n == 100) {
			return true
		}
	}
	return false
}

// motions adds to asks what decls say of animations.
func motions(asks, decls []decl) []decl {
	for _, d := range decls {
		if d.p == pMotion || d.p == pPace {
			asks = append(asks, d)
		}
	}
	return asks
}

// runs are the steps that an element can stay on.
type runs struct {
	ends   []ruleSel   // those that its animations end on
	held   [][]ruleSel // those of each animation that can stay at any step
	sway   sway        // what an animation with values past those of its steps can do to the colours
	lost   bool        // there are too many, or what they do is not known
	quirky bool        // see rule.quirky
	moves  bool        // one of them changes more than how the element is painted
}

func (r *runs) any() bool { return r.lost || len(r.ends)+len(r.held) > 0 || r.sway != sway{} }

// paintProps are the properties a step can set without a change to the size or the place of a box.
var paintProps = map[prop]bool{
	pOpacity: true, pOpacityWebkit: true, pFilter: true, pTransform: true, pTransformMoz: true, pScale: true, pTranslate: true,
	pRotate: true, pOriginX: true, pOriginY: true, pOriginXAlt: true, pOriginYAlt: true, pClip: true, pClipPath: true, pBlend: true, pMask: true, pBgColour: true, pBgImage: true, pBackface: true,
	pVisibility: true, pColour: true, pFill: true, pSecurity: true,
}

// runs works out which steps an element can stay on, from all that is said about its animations.
// An animation that a later rule takes away counts too, as in walker.stirs.
func (w *walker) runs(asks []decl) (out runs) {
	if len(asks) == 0 || len(w.sheet.steps) == 0 {
		return out
	}
	type run struct {
		name string
		pace pace
		bare bool // only its name is known here
	}
	var all []run
	note := func(name string, p pace, bare bool) {
		if len(w.sheet.steps[name]) == 0 {
			return
		}
		at := slices.IndexFunc(all, func(r run) bool { return r.name == name })
		if at < 0 {
			at, all = len(all), append(all, run{name: name})
		}
		all[at].pace, all[at].bare = all[at].pace|p, all[at].bare || bare
	}
	var every, some pace // what is said of each of them, and of some of them
	for _, d := range asks {
		if !w.m.pay(1 + len(d.v)/8 + len(all)) {
			return out
		}
		for _, part := range splitTop(d.v, isComma) {
			low := asciiLower(cssTrim(part))
			if d.p == pPace {
				every |= paceOf(part, false)
				continue
			}
			p := paceOf(part, true)
			if some |= p; p&paceOdd != 0 && (isOpaque(part) || strings.Contains(part, `\`)) || low == "inherit" || low == "revert-layer" {
				if len(w.sheet.names) > maxStepsHere {
					out.lost = true
					return out
				}
				for _, name := range w.sheet.names {
					note(name, p|paceStuck, true)
				}
				continue
			}
			words := cssWords(part, "")
			for _, word := range words {
				note(motionName(word), p, len(words) == 1)
			}
			if len(all) > maxStepsHere {
				out.lost = true
				return out
			}
		}
	}
	count := 0
	for _, r := range all {
		p := r.pace | every
		if r.bare {
			p |= some
		}
		steps := w.sheet.steps[r.name]
		if !w.m.pay(len(steps)) {
			return out
		}
		for _, s := range steps {
			p |= s.pace
		}
		held := p&paceStuck != 0 || p&(paceTurned|paceFills) == paceTurned|paceFills
		if !held && p&paceFills == 0 {
			continue // the element gets its own style back
		}
		var kept []ruleSel
		for _, s := range steps {
			if len(s.r.decls) == 0 || !held && !s.last {
				continue
			}
			if count++; count > maxStepsHere {
				out.lost = true
				return out
			}
			kept = append(kept, s.ruleSel)
			out.quirky = out.quirky || s.r.quirky
			for _, d := range s.r.decls {
				out.moves = out.moves || !paintProps[d.p]
				if !held || p&paceOdd == 0 {
					continue
				}
				switch d.p {
				case pColour, pFill:
					out.sway.text = anyGlow
				case pBgColour:
					out.sway.ground = anyGlow
				case pVisibility, pDisplay, pBgImage: // these have no values in between
				default:
					out.lost = true
				}
			}
		}
		if !held {
			out.ends = append(out.ends, kept...)
		} else if len(kept) > 0 {
			out.held = append(out.held, kept)
		}
	}
	n := len(out.held)
	out.lost = out.lost || n > maxHeld || n == 2 && len(out.held[0])*len(out.held[1]) > maxStepPairs
	return out
}

// moment says where in an animation a step is that runs.each gives.
type moment uint8

const (
	atEnd     moment = iota // the animation ends on it
	atFirst                 // it is the first one of an animation that can stay at any step
	atFurther               // it is a further one of the same animation
)

// each calls visit with the steps that can hold at once, until it returns true.
func (r *runs) each(visit func(at moment, with ...ruleSel) bool) bool {
	for _, s := range r.ends {
		if visit(atEnd, s) {
			return true
		}
	}
	if len(r.ends) > 1 {
		// Which one is written last in the style that wins is not worked out.
		back := slices.Clone(r.ends)
		slices.Reverse(back)
		if visit(atEnd, r.ends...) || visit(atEnd, back...) {
			return true
		}
	}
	held := func(at moment, with ...ruleSel) bool {
		return visit(at, with...) || len(r.ends) > 0 && visit(atFurther, slices.Concat(r.ends, with)...)
	}
	for _, steps := range r.held {
		at := atFirst
		for _, s := range steps {
			if held(at, s) {
				return true
			}
			at = atFurther
		}
	}
	if len(r.held) == 2 {
		for _, a := range r.held[0] {
			for _, b := range r.held[1] {
				if held(atFirst, a, b) || held(atFirst, b, a) {
					return true
				}
			}
		}
	}
	return false
}

// glow is a range of how light a colour can be: see luminance.
type glow struct {
	lo, hi float64
	on     bool
}

var anyGlow = glow{0, 1, true}

func (g glow) join(o glow) glow {
	switch {
	case !o.on:
		return g
	case !g.on:
		return o
	}
	return glow{min(g.lo, o.lo), max(g.hi, o.hi), true}
}

// follows are the values of a colour that take the one of what is around it.
var follows = words("inherit unset revert revert-layer revert-rule currentcolor")

// under is g with col painted over it.
func (g glow) under(col rgba) glow {
	if g.on {
		l := luminance(col) * col.a
		g.lo, g.hi = g.lo*(1-col.a)+l, g.hi*(1-col.a)+l
	}
	return g
}

// glowBetween is how light the colours from a to b are.
func glowBetween(a, b rgba) (g glow) {
	const parts = 8
	for i := range parts + 1 {
		b.a = float64(i) / parts
		l := luminance(over(b, a))
		g = g.join(glow{l, l, true})
	}
	return g
}

// sway is how light the text of an element, and what is under it, can be in an animation that can
// stay at any step, or between two. The element can also be more solid than its alpha says: solid is
// by how much, as a part of that.
type sway struct {
	text, ground glow
	solid        float64
}

func (s sway) join(o sway) sway {
	return sway{s.text.join(o.text), s.ground.join(o.ground), max(s.solid, o.solid)}
}

// hides is true when text of this colour is not seen on bg, or can come to a point where it is not.
func (s sway) hides(text, bg rgba) bool {
	if !s.text.on && !s.ground.on {
		return contrast(text, bg) < minContrast
	}
	t, g := luminance(text), luminance(bg)
	on, under := s.text.join(glow{t, t, true}), s.ground.join(glow{g, g, true})
	return max(on.lo, under.lo)+.05 < minContrast*(min(on.hi, under.hi)+.05)
}

// ink is the colour of the text. ok is false when that is not known.
func (c *computed) ink() (col rgba, ok bool) {
	if c.fillSet {
		return c.fill, !c.fillHidden
	}
	return c.colour, !c.colourHidden
}

// passes notes in c what an animation shows on its way from the style from to the style to. It
// is true when the element can be out of sight there.
func (c *computed) passes(from, to *computed) bool {
	if a, ok := from.ink(); ok {
		if b, ok := to.ink(); ok && a != b {
			c.sway.text = c.sway.text.join(glowBetween(a, b))
		}
	}
	if from.bgKnown && to.bgKnown && from.bg != to.bg {
		c.sway.ground = c.sway.ground.join(glowBetween(from.bg, to.bg))
	}
	a, b := from.own[pClipPath], to.own[pClipPath]
	return a != b && strings.Contains(a, "polygon(") && strings.Contains(b, "polygon(")
}

// turns is true when an element that goes from the style c to the style to can be seen from
// its side on the way there, or can be taken out of sight by a turn.
func (c *computed) turns(to *computed) bool {
	for _, p := range [...]prop{pTransform, pTransformMoz, pScale, pRotate} {
		if a, b := c.own[p], to.own[p]; a != b && (turnsAway(p, a) || turnsAway(p, b)) {
			return true
		}
	}
	return c.swings(to)
}

// turnsAway is true for a value that draws a box mirrored, or turned so far out of the page that
// it is seen from its side on the way there.
func turnsAway(p prop, v string) bool {
	// Math can give less than 0.
	below := func(list []string) bool {
		return slices.ContainsFunc(list, func(a string) bool { return numberEnd(a, 0) == 0 || belowZero(a) })
	}
	if v == "" || v == "none" || globalWords[v] {
		return false
	}
	if p == pScale {
		return below(cssWords(v, ""))
	}
	if p == pRotate {
		x, y, _, deg, ok := parseRotate(cssWords(v, ""))
		return !ok || (x != 0 || y != 0) && math.Abs(deg) > 85
	}
	list, ok := funcList(v)
	if !ok {
		return true
	}
	far := func(a string) bool {
		deg, ok := angle(cssTrim(a))
		return !ok || math.Abs(deg) > 85 || deg == 0 && strings.ContainsAny(a, "123456789")
	}
	for _, f := range list {
		args := f.list()
		switch f.name {
		case "scale", "scalex", "scaley", "scale3d":
			if below(args) {
				return true
			}
		case "rotatex", "rotatey", "skew", "skewx", "skewy":
			if slices.ContainsFunc(args, far) {
				return true
			}
		case "rotate3d":
			if len(args) != 4 || (cssTrim(args[0]) != "0" || cssTrim(args[1]) != "0") && far(args[3]) {
				return true
			}
		case "matrix":
			var m [4]float64
			for i := range min(4, len(args)) {
				if m[i], ok = cssNumber(args[i]); !ok {
					return true
				}
			}
			if m[0]*m[3] < m[1]*m[2] {
				return true
			}
		case "matrix3d":
			return true
		}
	}
	return false
}

// fade gives c the lower opacity of c and o, and notes the higher one.
func (c *computed) fade(o *computed) {
	most := max(c.alpha, c.alphaWebkit, c.opacity()*(1+c.sway.solid), o.alpha, o.alphaWebkit, o.opacity()*(1+o.sway.solid))
	c.alpha, c.behind = lower(c.alpha, c.behind, o.alpha, o.behind)
	c.alphaWebkit, c.behindWebkit = lower(c.alphaWebkit, c.behindWebkit, o.alphaWebkit, o.behindWebkit)
	if least := c.opacity(); least > 0 {
		c.sway.solid = most/least - 1
	}
}

// follow makes the style o of a step the same as c in what c has noted of it, so that an
// animation with many colours is not many styles.
func (c *computed) follow(o *computed) {
	c.fade(o)
	o.alpha, o.behind, o.alphaWebkit, o.behindWebkit = c.alpha, c.behind, c.alphaWebkit, c.behindWebkit
	if a, ok := c.ink(); ok && a.a >= 1 {
		if b, ok := o.ink(); ok && b.a >= 1 {
			o.colour, o.fill, o.fillSet, o.colourHidden, o.fillHidden = c.colour, c.fill, c.fillSet, c.colourHidden, c.fillHidden
		}
	}
	if c.bgKnown && o.bgKnown {
		o.bg = c.bg
	}
	o.sway = o.sway.join(c.sway)
}
