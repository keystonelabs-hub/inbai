// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"math/bits"

	"golang.org/x/net/html"
)

const (
	// maxCachedStyles bounds the number of unique computed styles interned per view.
	maxCachedStyles = 4096
	// maxNodeStyles bounds how many parent variants are cached per element in a view.
	maxNodeStyles = 3
)

// disableStyleCache is toggled by tests to verify cached and uncached reads agree.
var disableStyleCache bool

// stylePool provides reusable computed structs for temporary style lookups
// (such as width probing) so they do not escape to the heap.
type stylePool struct {
	buf []*computed
	top int
}

func (p *stylePool) take() *computed {
	if p.top == len(p.buf) {
		p.buf = append(p.buf, new(computed))
	}
	c := p.buf[p.top]
	p.top++
	return c
}

func (p *stylePool) drop() {
	p.top--
}

func (w *walker) takeStyle() *computed {
	if w.pool == nil {
		return new(computed)
	}
	return w.pool.take()
}

func (w *walker) dropStyle() {
	if w.pool != nil {
		w.pool.drop()
	}
}

// singleMatch caches w.match(n) in single-view messages (where w.seen is nil),
// replaying the exact step count on reuse.
type singleMatch struct {
	f     *matched
	steps int
	pays  bool
	below int
}

var emptyMatched = &matched{}

// sheetSnap captures the mutable sheet flags that resolve depends on.
type sheetSnap struct {
	flags [5]bool
	below int
}

func snapOf(sh *sheet) sheetSnap {
	return sheetSnap{
		flags: [5]bool{sh.capitals, sh.spaces, sh.widens, sh.reflows, sh.unread},
		below: len(sh.below),
	}
}

// cachedStyle caches a single-style resolution (len(alts)==0 && one) for one node
// under one parent style in one view.
type cachedStyle struct {
	parentID     uint32
	resultID     uint32
	parentStarts *html.Node
	setsStarts   bool
	singleView   bool
	floated      bool
	pulled       bool
	snap         sheetSnap
	hide         bool

	// Exact step accounting for style() after w.match(n).
	directSteps int // apply + trim direct subtractions
	paySteps    int // settle pay (+ body read)

	// Side effects of w.beside(&c).
	setsFloated bool
	setsLed     bool
	setsPulled  bool

	next *cachedStyle
}

// contentStyleKey keys the style cache for plain elements with no matched CSS rules
// and no non-style HTML attributes, allowing identical siblings to share resolved styles
// even on the first pass.
type contentStyleKey struct {
	parentID  uint32
	tag       string
	styleAttr string
	flags     uint16
	snap      sheetSnap
	hints     tableHints
}

// styleCache keeps matched rules and resolved styles across readings of a view.
type styleCache struct {
	matches   map[*html.Node]*singleMatch
	nodes     map[*html.Node]*cachedStyle
	byContent map[contentStyleKey]*cachedStyle
	pool      []computed
	byHash    map[uint64][]uint32
	tmp       computed
}

func newStyleCache(singleView bool) *styleCache {
	sc := &styleCache{
		nodes:     map[*html.Node]*cachedStyle{},
		byContent: map[contentStyleKey]*cachedStyle{},
		byHash:    map[uint64][]uint32{},
	}
	if singleView {
		sc.matches = map[*html.Node]*singleMatch{}
	}
	return sc
}

// clearStyleTransient zeroes fields that resolve() either unconditionally overwrites
// (around, out, sizes, reaches, holds) or never reads and only copies verbatim from parent.
func clearStyleTransient(c *computed) {
	c.around, c.out, c.sizes, c.reaches, c.holds, c.starts = nil, nil, nil, extentX{}, 0, nil
	c.found, c.spots = nil, nil
	c.leastW, c.leastIn, c.wordsW, c.lineW = 0, 0, 0, 0
	c.rightW, c.rightLess, c.rightShare = 0, 0, false
	c.hugs, c.isSnug = fit{}, false
	c.fitted, c.atLeast, c.atLeastIs = false, 0, 0
	c.endsLine, c.held, c.rowWide, c.lineWord = false, false, 0, 0
	c.most = 0
	c.atEnd, c.endsKnown, c.endSure, c.endMore, c.endFits, c.endIn, c.spot = fit{}, false, false, 0, false, 0, spot{}
	c.floatLeft, c.floatRight, c.drifts, c.lineLast, c.unshared = false, false, false, false, false
}

// copyStyleTransient copies the parent fields that resolve() never reads or modifies
// (inherited verbatim via c = *parent) onto dst, and binds around/out/starts.
func copyStyleTransient(dst, parent *computed, n *html.Node, setsStarts bool) {
	dst.around, dst.out = &parent.box, &parent.pos
	if setsStarts {
		dst.starts = n
	} else {
		dst.starts = parent.starts
	}
	dst.found, dst.spots = parent.found, parent.spots
	dst.leastW, dst.leastIn, dst.wordsW, dst.lineW = parent.leastW, parent.leastIn, parent.wordsW, parent.lineW
	dst.rightW, dst.rightLess, dst.rightShare = parent.rightW, parent.rightLess, parent.rightShare
	dst.hugs, dst.isSnug = parent.hugs, parent.isSnug
	dst.fitted, dst.atLeast, dst.atLeastIs = parent.fitted, parent.atLeast, parent.atLeastIs
	dst.endsLine, dst.held, dst.rowWide, dst.lineWord = parent.endsLine, parent.held, parent.rowWide, parent.lineWord
	dst.most = parent.most
	dst.atEnd, dst.endsKnown, dst.endSure, dst.endMore, dst.endFits, dst.endIn, dst.spot = parent.atEnd, parent.endsKnown, parent.endSure, parent.endMore, parent.endFits, parent.endIn, parent.spot
	dst.floatLeft, dst.floatRight, dst.drifts, dst.lineLast, dst.unshared = parent.floatLeft, parent.floatRight, parent.drifts, parent.lineLast, parent.unshared
}

// sameStyleParent reports whether parent (ignoring transient fields) equals cached.
// parent is temporarily cleared and restored in place to avoid a struct copy.
func sameStyleParent(parent, cached *computed) bool {
	around, out, sizes, reaches, holds, starts := parent.around, parent.out, parent.sizes, parent.reaches, parent.holds, parent.starts
	found, spots := parent.found, parent.spots
	leastW, leastIn, wordsW, lineW := parent.leastW, parent.leastIn, parent.wordsW, parent.lineW
	rightW, rightLess, rightShare := parent.rightW, parent.rightLess, parent.rightShare
	hugs, isSnug := parent.hugs, parent.isSnug
	fitted, atLeast, atLeastIs := parent.fitted, parent.atLeast, parent.atLeastIs
	endsLine, held, rowWide, lineWord := parent.endsLine, parent.held, parent.rowWide, parent.lineWord
	most := parent.most
	atEnd, endsKnown, endSure, endMore, endFits, endIn, spot := parent.atEnd, parent.endsKnown, parent.endSure, parent.endMore, parent.endFits, parent.endIn, parent.spot
	floatLeft, floatRight, drifts, lineLast, unshared := parent.floatLeft, parent.floatRight, parent.drifts, parent.lineLast, parent.unshared

	clearStyleTransient(parent)
	eq := *parent == *cached

	parent.around, parent.out, parent.sizes, parent.reaches, parent.holds, parent.starts = around, out, sizes, reaches, holds, starts
	parent.found, parent.spots = found, spots
	parent.leastW, parent.leastIn, parent.wordsW, parent.lineW = leastW, leastIn, wordsW, lineW
	parent.rightW, parent.rightLess, parent.rightShare = rightW, rightLess, rightShare
	parent.hugs, parent.isSnug = hugs, isSnug
	parent.fitted, parent.atLeast, parent.atLeastIs = fitted, atLeast, atLeastIs
	parent.endsLine, parent.held, parent.rowWide, parent.lineWord = endsLine, held, rowWide, lineWord
	parent.most = most
	parent.atEnd, parent.endsKnown, parent.endSure, parent.endMore, parent.endFits, parent.endIn, parent.spot = atEnd, endsKnown, endSure, endMore, endFits, endIn, spot
	parent.floatLeft, parent.floatRight, parent.drifts, parent.lineLast, parent.unshared = floatLeft, floatRight, drifts, lineLast, unshared
	return eq
}

// hashComputed computes a fast, allocation-free hash of the key fields of a
// cleared computed struct for bucket lookup in styleCache.pool. Exact struct
// equality is always verified against pool[id].
func hashComputed(c *computed) uint64 {
	const prime = 0x9e3779b97f4a7c15
	var h uint64 = 0xcbf29ce484222325
	mix := func(v uint64) {
		h ^= v
		h *= prime
		h = bits.RotateLeft64(h, 27)
	}
	mixF := func(f float64) {
		if f == 0 {
			mix(0)
		} else {
			mix(math.Float64bits(f))
		}
	}
	mixS := func(s string) {
		mix(uint64(len(s)))
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 0x100000001b3
		}
	}
	for i := range c.own {
		if s := c.own[i]; s != "" {
			mix(uint64(i + 1))
			mixS(s)
		}
	}
	mixF(c.wide)
	mixF(c.slim)
	mixF(c.room)
	mixF(c.roomSlim)
	mixF(c.font)
	mixF(c.rem)
	mixF(c.minH)
	mixF(c.maxH)
	mixF(c.clipW)
	mixF(c.clipH)
	mixF(c.box.at)
	mixF(c.box.wide)
	mixF(c.box.err)
	mixF(c.pos.at)
	mixF(c.pos.wide)
	mixF(c.pos.err)
	mixF(c.longer)
	mixF(c.alpha)
	mixF(c.lineTimes)
	mixF(c.linePx)
	mixF(c.spare)
	mixF(c.up)
	mixF(c.shiftX)
	mixF(c.colX)
	mixF(c.rims.top)
	mixF(c.rims.left)
	mixF(c.cellGap.across.px)
	mixF(c.cellGap.down.px)
	if c.align != "" {
		mixS(c.align)
	}
	flags := uint64(c.kids) | uint64(c.space)<<4 | uint64(c.shut)<<8 | uint64(c.ways)<<12 | uint64(c.leans)<<20 | uint64(c.rise)<<40 | uint64(c.listNum)<<44
	if c.inClip {
		flags |= 1 << 28
	}
	if c.inCut {
		flags |= 1 << 29
	}
	if c.rtl {
		flags |= 1 << 30
	}
	if c.nowrap {
		flags |= 1 << 31
	}
	if c.aged {
		flags |= 1 << 32
	}
	if c.forgets {
		flags |= 1 << 33
	}
	if c.quirk {
		flags |= 1 << 34
	}
	if c.dark {
		flags |= 1 << 35
	}
	if c.mixed {
		flags |= 1 << 36
	}
	if c.vague {
		flags |= 1 << 37
	}
	if c.collapses {
		flags |= 1 << 38
	}
	if c.invisible {
		flags |= 1 << 39
	}
	if c.shows.cuts {
		flags |= 1 << 56
	}
	if c.posShows.cuts {
		flags |= 1 << 57
	}
	if c.placed {
		flags |= 1 << 58
	}
	if c.off {
		flags |= 1 << 59
	}
	if c.aside {
		flags |= 1 << 60
	}
	mix(flags)
	mixF(c.colour.r + c.colour.g*256 + c.colour.b*65536)
	mixF(c.bg.r + c.bg.g*256 + c.bg.b*65536)
	return h
}

func (sc *styleCache) intern(c *computed) (uint32, bool) {
	sc.tmp = *c
	clearStyleTransient(&sc.tmp)
	sum := hashComputed(&sc.tmp)
	bucket := sc.byHash[sum]
	for _, id := range bucket {
		if sc.pool[id] == sc.tmp {
			return id, true
		}
	}
	if len(sc.pool) >= maxCachedStyles || len(bucket) >= 16 {
		return 0, false
	}
	id := uint32(len(sc.pool))
	sc.pool = append(sc.pool, sc.tmp)
	sc.byHash[sum] = append(bucket, id)
	return id, true
}

// contentKey returns the content-addressed cache key for n if n is a plain element
// whose resolved style depends only on its tag, optional style attribute, parent style,
// and local position booleans.
func (w *walker) contentKey(n *html.Node, f *matched, parent *computed, snap sheetSnap) (ck contentStyleKey, ok bool) {
	if len(f.rules) != 0 || n.Namespace != "" || parent.collapses || w.sheet.lines[n] {
		return ck, false
	}
	if parent.grid() || (parent.flex() && parent.column()) {
		return ck, false
	}
	switch n.Data {
	case "html", "body", "ol", "ul", "li", "option", "select", "input":
		return ck, false
	}
	var styleAttr string
	switch len(n.Attr) {
	case 0:
	case 1:
		if n.Attr[0].Key != "style" || n.Attr[0].Namespace != "" {
			return ck, false
		}
		styleAttr = n.Attr[0].Val
	default:
		return ck, false
	}
	var inTable bool
	var hints tableHints
	if n.Data == "table" || n.Data == "td" || n.Data == "th" {
		if t := w.table(n); t != nil {
			inTable = true
			hints = *t
		}
	}
	parentID, ok := w.cache.intern(parent)
	if !ok {
		return ck, false
	}
	var flags uint16
	if leads(n) {
		flags |= 1 << 0
	}
	if parent.aside || parent.over {
		if first(n) {
			flags |= 1 << 1
		}
		if pushed(n, parent.starts) {
			flags |= 1 << 2
		}
	}
	if n.Parent != nil && n.Parent.Type == html.ElementNode && !parent.boxed(n.Parent.Data) {
		flags |= 1 << 3
	}
	if w.singleView {
		flags |= 1 << 4
	}
	if w.floated {
		flags |= 1 << 5
	}
	if w.pulled {
		flags |= 1 << 6
	}
	if n.DataAtom == 0 {
		flags |= 1 << 7
	}
	if inTable {
		flags |= 1 << 8
	}
	return contentStyleKey{
		parentID:  parentID,
		tag:       n.Data,
		styleAttr: styleAttr,
		flags:     flags,
		snap:      snap,
		hints:     hints,
	}, true
}

func (sc *styleCache) storeContent(ck contentStyleKey, n *html.Node, parent, res *computed, hide bool, directSteps, paySteps int) {
	if len(sc.byContent) >= maxCachedStyles {
		return
	}
	if res.starts != n && res.starts != parent.starts {
		return
	}
	if res.own[pOldBox] != "" || parent.own[pOldBox] != "" || res.own[pLineClamp] != "" || res.collapses {
		return
	}
	if res.lineSrc != nil && res.lineSrc != parent.lineSrc {
		return
	}
	if res.trim != nil || res.strip != nil {
		return
	}
	resultID, ok := sc.intern(res)
	if !ok {
		return
	}
	setsPulled := false
	for _, p := range []prop{pMarginTop, pMarginBottom} {
		if res.own[p] != "" {
			if v, _ := res.px(p, res.room); v < -startRoom {
				setsPulled = true
				break
			}
		}
	}
	sc.byContent[ck] = &cachedStyle{
		parentID:    ck.parentID,
		resultID:    resultID,
		setsStarts:  res.starts == n,
		hide:        hide,
		directSteps: directSteps,
		paySteps:    paySteps,
		setsFloated: res.floats(),
		setsLed:     res.own[pFloat] == "left" && !res.zeroSized(),
		setsPulled:  setsPulled,
	}
}

func (sc *styleCache) lookup(n *html.Node, parent *computed, singleView, floated, pulled bool, snap sheetSnap) *cachedStyle {
	for e := sc.nodes[n]; e != nil; e = e.next {
		if e.parentStarts == parent.starts && e.singleView == singleView && e.floated == floated && e.pulled == pulled && e.snap == snap &&
			sameStyleParent(parent, &sc.pool[e.parentID]) {
			return e
		}
	}
	return nil
}

func (sc *styleCache) store(n *html.Node, parent, res *computed, singleView, floated, pulled bool, snap sheetSnap, hide bool, directSteps, paySteps int) {
	if res.starts != n && res.starts != parent.starts {
		return
	}
	count := 0
	for e := sc.nodes[n]; e != nil; e = e.next {
		count++
		if count >= maxNodeStyles {
			return
		}
	}
	parentID, ok := sc.intern(parent)
	if !ok {
		return
	}
	resultID, ok := sc.intern(res)
	if !ok {
		return
	}
	setsPulled := false
	for _, p := range []prop{pMarginTop, pMarginBottom} {
		if res.own[p] != "" {
			if v, _ := res.px(p, res.room); v < -startRoom {
				setsPulled = true
				break
			}
		}
	}
	e := &cachedStyle{
		parentID:     parentID,
		resultID:     resultID,
		parentStarts: parent.starts,
		setsStarts:   res.starts == n,
		singleView:   singleView,
		floated:      floated,
		pulled:       pulled,
		snap:         snap,
		hide:         hide,
		directSteps:  directSteps,
		paySteps:     paySteps,
		setsFloated:  res.floats(),
		setsLed:      res.own[pFloat] == "left" && !res.zeroSized(),
		setsPulled:   setsPulled,
		next:         sc.nodes[n],
	}
	sc.nodes[n] = e
}
