// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"strings"

	"golang.org/x/net/html"
)

// This file works out how much room the boxes in a flex row or a grid leave for one of them:
// see side.go.

// taken is how much of the room of a flex row the boxes in it beside n take for sure, where row
// is the style of the row and rowNode the box it is.
func (w *walker) taken(n, rowNode *html.Node, row *computed, room float64) float64 {
	all, ok := w.sizes.fits[fitKey{rowNode, room, fitTaken, w.sizes.bare}]
	if !ok {
		if room == infinite || row.own[pOldBox] != "" {
			return 0
		}
		count := 0
		for ch := rowNode.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
			if ch.Type != html.ElementNode {
				continue
			}
			px, there := w.needing(ch, row, room, needWord)
			if !there {
				continue
			}
			count++
			all.least += px
			w.keep(fitKey{ch, room, fitTaken, w.sizes.bare}, fit{least: px})
		}
		all.least += row.gap(pGapX) * float64(max(0, count-1))
		w.keep(fitKey{rowNode, room, fitTaken, w.sizes.bare}, all)
	}
	return max(0, all.least-w.sizes.fits[fitKey{n, room, fitTaken, w.sizes.bare}].least)
}

// keep remembers f.
func (w *walker) keep(key fitKey, f fit) {
	w.sizes.fits[key] = f
}

// needs is how much room ch takes for sure in a flex row or a grid with the style row, which has
// room.
// there is false when it may take none.
func (w *walker) needs(ch *html.Node, row *computed, room float64) (px float64, there bool) {
	return w.needing(ch, row, room, needBox)
}

// need is what counts for needing.
type need uint8

const (
	needBox  need = iota // the sizes of the box
	needWord             // and its longest word, for a box that is no narrower than that
	needLine             // and its longest line, for a box that is as wide as its text on one line
)

// needing is needs, with what kind says counts too.
func (w *walker) needing(ch *html.Node, row *computed, room float64, kind need) (px float64, there bool) {
	if _, open := attrOf(ch, "open"); !w.m.read(ch) || !w.m.pay(1) || w.gone[ch] || ch.Data == "dialog" && !open {
		return 0, false
	}
	c, own, hide := w.style(ch, row, nil)
	if len(own) > 0 || hide || c.maybe != nil || c.own[pDisplay] == "none" || c.own[pDisplay] == "contents" || c.outOfFlow() ||
		c.strange() || dropTags[ch.Data] {
		return 0, false
	}
	// length is a length that there is no doubt about.
	length := func(p prop) (float64, bool) {
		raw := c.own[p]
		if part, ok := strings.CutSuffix(raw, "%"); ok {
			v, ok := cssNumber(part)
			return v / 100 * room, ok && !row.grid()
		}
		v, state := c.px(p, room)
		return v, state == lenKnown && !strings.Contains(raw, "%")
	}
	margins, pads := 0.0, 0.0
	for _, p := range []prop{pMarginLeft, pMarginRight} {
		v, ok := length(p)
		if !ok && !c.auto(p) {
			return 0, false
		}
		margins += v
	}
	for _, p := range []prop{pPadLeft, pPadRight} {
		if v, ok := length(p); ok {
			pads += v
		}
	}
	shrink, ok := c.factor(pShrink, 1)
	stiff := ok && shrink == 0
	basis, ok := length(pBasis)
	if row.grid() {
		stiff = true
		basis, ok = length(pWidth)
	} else if sizeWord(c.own[pBasis]) == "" && c.own[pBasis] != "content" {
		basis, ok = length(pWidth)
	}
	if isPicture(ch) && !c.scrollBox() && c.auto(pMinWidth) {
		if stiff = true; !ok && c.auto(pWidth) {
			f := w.pictureFit(ch, &c)
			basis, ok = f.most, f.less == 0
		}
	}
	if stiff && ok {
		px = c.boxOf(ch.Data, basis, pads)
		if v, ok := length(pMaxWidth); ok {
			px = min(px, c.boxOf(ch.Data, v, pads))
		} else if sizeWord(c.own[pMaxWidth]) != "" {
			px = 0
		}
	}
	if v, ok := length(pMinWidth); ok {
		px = max(px, c.boxOf(ch.Data, v, pads))
	} else if shape, sure := c.shape(); kind != needBox && (row.grid() || !row.column()) && c.auto(pMinWidth) && !c.scrollBox() && shape == 0 && sure &&
		c.stays() && c.kids == kidsFlow && wordTags[ch.Data] && ch.Namespace == "" {
		// It is as wide as its longest word, or as its width when that is less.
		long := w.longWord(ch, &c, 0, kind == needLine) + pads
		for _, p := range []prop{pWidth, pMaxWidth} {
			if v, ok := length(p); ok {
				long = min(long, c.boxOf(ch.Data, v, pads))
			} else if !c.auto(p) && c.own[p] != "none" {
				long = 0
			}
		}
		px = max(px, long)
	}
	return max(px, pads) + margins, true
}

// wordTags are the elements whose words longWord reads.
var wordTags = words("div p span a b i u s em strong font small big center h1 h2 h3 h4 h5 h6 ul ol li blockquote " +
	"section article header footer main nav aside address strike del ins mark cite abbr code")

// longWord is how wide the longest word in n is for sure, in the narrowest letters. n has the
// style c. Only letters and digits count as a word, and only text that is set as most text is.
// With line, a space does not end the word.
func (w *walker) longWord(n *html.Node, c *computed, depth int, line bool) (px float64) {
	if depth > maxDepth || c.fontUnknown || c.fontBy != (rates{}) || c.breakAny || c.wrapAny || c.spacing < 0 || c.indent < 0 {
		return 0
	}
	for _, p := range []prop{pMarginLeft, pMarginRight} {
		if v, state := c.px(p, 0); depth > 0 && !c.auto(p) && (state != lenKnown || v < 0 || strings.Contains(c.own[p], "%")) {
			return 0
		}
	}
	for ch := n.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			if !w.m.pay(1 + len(ch.Data)/8) {
				return 0
			}
			px = max(px, c.longRun(ch.Data, line))
		case html.ElementNode:
			if !wordTags[ch.Data] || ch.Namespace != "" || !w.m.read(ch) || !w.m.pay(1) || w.gone[ch] {
				continue
			}
			in, own, hide := w.style(ch, c, nil)
			if len(own) > 0 || hide || in.maybe != nil || in.own[pDisplay] == "none" || in.outOfFlow() || in.floats() || in.strange() ||
				in.cuts() || in.hard(pOverflowX) || in.kids != kidsFlow || partOf(ch.Data, in.own[pDisplay]) != partNone || !in.stays() {
				continue
			}
			if !in.auto(pWidth) || !in.auto(pMaxWidth) && in.own[pMaxWidth] != "none" {
				continue
			}
			px = max(px, w.longWord(ch, &in, depth+1, line))
		}
	}
	if w.m.spent {
		return 0
	}
	return px
}

// track is a column of a grid: at least low wide, and at most high.
type track struct {
	low, high float64
	part      float64 // its part of the room that is left, in fr
	fr        bool    // it takes only that part
	rest      bool    // it can take the room that is left, whatever high is
	holds     bool    // it is at least held wide
	words     bool    // it can grow to held
	line      bool    // it is as wide as the longest line in it
	share     bool    // it is wider where the grid is
	held      float64 // how wide the boxes in it can make it: see holding
	all       float64 // how wide the boxes in it are when no line in them is broken
	firm      float64 // how wide it is at least in each window
	soft      bool    // firm goes by the width of the grid or by what is in the column
	word      float64 // how wide the longest word in it makes it at least, which firm counts too
	end       float64 // how far from the start of the grid it ends at most
	least     float64 // the least size it names, also when low does not count it
}

// trackOf reads the size of a column in a grid with the style c, which has room.
func trackOf(raw string, c *computed, room float64) (t track, ok bool) {
	size := func(v string, least bool) bool {
		if part, is := strings.CutSuffix(v, "fr"); is {
			px, ok := cssNumber(part)
			t.part, t.fr, t.rest = px, true, true
			return ok && px >= 0 && !least
		}
		switch v {
		case "auto":
			t.holds, t.rest = t.holds || least, !least
			return true
		case "min-content":
			t.holds, t.words = t.holds || least, true
			return true
		case "max-content":
			t.rest, t.line = true, least
			return !least
		}
		share := strings.Contains(v, "%")
		if t.share = t.share || share; share && room == infinite {
			t.high = infinite
			return true
		}
		l, ok := evalLength(v, lenCtx{c.font, room, c.rem, c.win})
		if t.high = max(t.high, l.v); least && (!share || !strings.Contains(v, "(")) {
			t.low = max(0, l.v)
		}
		if least {
			t.least = max(0, l.v)
		}
		if least && ok && (!share || c.sureWide(room)) && !asksWindow(v) && !c.fontUnknown && c.fontBy == (rates{}) {
			t.firm = t.low
		}
		return ok && !c.remUnknown && (!l.unitless || l.v == 0)
	}
	if in, is := strings.CutPrefix(raw, "minmax("); is {
		least, most, ok := strings.Cut(strings.TrimSuffix(in, ")"), ",")
		ok = ok && size(cssTrim(least), true) && size(cssTrim(most), false)
		if t.fr {
			t.high = t.low
		}
		return t, ok
	}
	if raw == "auto" || strings.HasSuffix(raw, "fr") {
		t.holds = true
		return t, size(raw, false)
	}
	return t, size(raw, true)
}

// sureWide is true when a box with the style c is as wide as room in each window, so a share
// of that is known.
func (c *computed) sureWide(room float64) bool {
	return room < infinite && room == c.wide && c.slim >= c.wide && !c.snug && !c.wideUnsure && c.wideBy == (rates{}) &&
		c.maybe == nil
}

// tracksOf reads the columns of a grid with the style c, which has room. With lines it reads
// one that is as wide as its longest line as well.
func tracksOf(c *computed, room float64, lines bool) []track {
	var out []track
	for _, raw := range cssWords(c.own[pGridTracks], "") {
		list, times := []string{raw}, 1.0
		if in, is := strings.CutPrefix(raw, "repeat("); is {
			count, rest, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			list = cssWords(rest, "")
			if count = cssTrim(count); count == "auto-fill" || count == "auto-fit" {
				// As many as there is room for. The other columns only make it fewer.
				all := 0.0
				for _, raw := range list {
					t, ok := trackOf(raw, c, room)
					if !ok || t.holds || t.words || t.rest {
						return nil
					}
					all += t.high + c.gap(pGapX)
				}
				times = max(1, math.Floor((room+c.gap(pGapX))/max(1, all)))
			} else if n, ok := wholeNumber(count); ok {
				times = n
			} else {
				return nil
			}
			if times < 1 || times > maxColumns {
				return nil
			}
		}
		some := make([]track, 0, len(list)) // each is read once, also when there are many of it
		for _, raw := range list {
			t, ok := trackOf(raw, c, room)
			if ok = ok || lines && t.line && raw == "max-content"; !ok {
				return nil
			}
			some = append(some, t)
		}
		if len(out)+int(times)*len(some) > maxColumns {
			return nil
		}
		for range int(times) {
			out = append(out, some...)
		}
	}
	return out
}

// holding is the columns of a grid with the style row, which is the box rowNode at depth. Each
// is at least as wide as held for the boxes in it. It is empty when they are not known.
func (w *walker) holding(rowNode *html.Node, row *computed, depth int, room float64) []track {
	key := fitKey{rowNode, room, fitItem, w.sizes.bare}
	if list, ok := w.sizes.tracks[key]; ok {
		return list
	}
	w.sizes.tracks[key] = nil
	if row.own[pGridTracks] == "" || row.own[pGridFlow] != "" || w.sheet.widens || row.strange() ||
		!w.m.pay(1+len(row.own[pGridTracks])/8) {
		return nil
	}
	list := tracksOf(row, room, true)
	if len(list) == 0 || !w.m.pay(len(list)) {
		return nil
	}
	for _, t := range list {
		if t.line && !w.turns(rowNode, row, len(list)).plain {
			return nil
		}
	}
	hold := func(from, to int, f fit) {
		if w.m.pay(1 + (to-from)/8) {
			for i := from; i < to; i++ {
				list[i].held, list[i].all = max(list[i].held, f.least), max(list[i].all, f.most)
			}
		}
	}
	any, kind := false, fitItem
	for _, t := range list {
		if any = any || t.holds || t.words || t.line; t.words {
			kind = fitAll
		}
	}
	for ch := rowNode.FirstChild; any && ch != nil && !w.m.spent; ch = ch.NextSibling {
		in, ok := computed{}, false
		if ch.Type == html.ElementNode {
			in, ok = w.styled(ch, row)
		}
		if !ok {
			continue
		}
		f, ok := w.itemFit(ch, &in, row, depth, kind)
		from, to, known := w.lines(ch, &in, rowNode, row, len(list))
		if known && to == from+1 && list[from].holds && list[from].rest {
			if px, there := w.needs(ch, row, room); there {
				list[from].low = max(list[from].low, px)
			}
		}
		if known && to == from+1 && list[from].holds && (list[from].rest || list[from].words) && in.still() {
			if px, there := w.needing(ch, row, room, needWord); there {
				list[from].firm, list[from].word = max(list[from].firm, px), max(list[from].word, px)
				list[from].low = max(list[from].low, px) // so the others get no more than the rest
			}
		}
		if known && to == from+1 && list[from].line && in.still() {
			if px, there := w.needing(ch, row, room, needLine); there {
				list[from].firm = max(list[from].firm, px)
				list[from].low = max(list[from].low, px)
			}
		}
		if !known {
			from, to = 0, len(list)
		}
		if !ok {
			f = unfit
		}
		hold(from, to, f)
	}
	if any && w.turns(rowNode, row, len(list)).loose {
		// The boxes are in it already: this is for the text and the added boxes.
		hold(0, len(list), w.itemsFit(rowNode, row, depth, fitItem))
	}
	left, parts := room-row.gap(pGapX)*float64(len(list)-1), 0.0
	for _, t := range list {
		left -= t.low
		parts += t.part
	}
	// The columns in fr share what the others leave. One that is wider than its part leaves
	// less for the others.
	share := left
	for i, t := range list {
		if t.fr {
			share += t.low
			list[i].high = 0
		}
	}
	for again, all := true, parts; again && w.m.pay(1+len(list)/8); {
		again = false
		one := max(0, share) / max(1, all)
		for i, t := range list {
			if t.fr && t.high == 0 && t.low > one*t.part {
				share, all, again = share-t.low, all-t.part, true
				list[i].high = t.low
			}
		}
		for i, t := range list {
			if t.fr && t.high == 0 && t.part > 0 && !again {
				list[i].high = one * t.part
			}
		}
	}
	// A column ends where the ones after it leave room for it, or where the ones up to it end
	// when each is as narrow as it can be, if that is further.
	fits, least, far := left, 0.0, 0.0
	for i, t := range list {
		most, base := t.high, t.low
		if t.words {
			most = max(most, t.held)
		}
		if t.rest && !t.fr {
			most = infinite
		}
		if t.holds {
			base = max(base, t.held)
		}
		if !t.fr {
			most = min(most, left+t.low)
		}
		list[i].high = max(base, most)
		list[i].high = max(list[i].high, t.least) // it does not give way when the columns do not fit
		if !t.holds && !t.fr {
			base = t.high
		}
		base = max(base, t.least)
		if i > 0 {
			fits, least, far = fits+row.gap(pGapX), least+row.gap(pGapX), far+row.gap(pGapX)
		}
		fits, least, far = fits+t.low, least+base, far+list[i].high
		list[i].end = min(far, max(fits, least))
	}
	for i, t := range list {
		list[i].soft = t.share || t.line
	}
	w.sizes.tracks[key] = list
	return list
}

// area is how wide the columns are that n is in, in a grid with the style row, which is the
// box rowNode at depth. ok is false when that is not known.
func (w *walker) area(n *html.Node, c *computed, rowNode *html.Node, row *computed, depth int, room float64) (px float64, ok bool) {
	list := w.holding(rowNode, row, depth, room)
	if len(list) == 0 || !w.m.pay(1+len(list)/8) {
		return 0, false
	}
	for _, t := range list {
		if t.line {
			return 0, false // how wide that one is is not known
		}
	}
	from, to, known := w.lines(n, c, rowNode, row, len(list))
	if !known {
		_, span, _, ok := placeOf(c, len(list))
		if !ok || span > 1 {
			return 0, false
		}
		for _, t := range list {
			px = max(px, t.high)
		}
		return px, true
	}
	for _, t := range list[from:to] {
		px += t.high
	}
	return px + row.gap(pGapX)*float64(to-from-1), true
}

// inGrid puts the box n in a grid where its column starts at least, in each window, when that is
// known, and makes it no wider than its columns. n has the style c and stands at depth.
func (w *walker) inGrid(n *html.Node, c *computed, depth int) {
	row := w.styles[depth-1]
	if r := &w.reread; r.boxes != nil && r.low != nil && *r.low {
		return // its place is not the same each time it is read
	}
	if n.Parent == nil || c.outOfFlow() || c.maybe != nil || row.maybe != nil || row.rtl || !c.still() ||
		strings.Contains(row.own[pGridTracks], "auto-fi") {
		return
	}
	gap := row.gap(pGapX)
	if raw := row.own[pGapX]; row.opaque(pGapX) || strings.Contains(raw, "%") || asksWindow(raw) {
		gap = 0
	}
	named := !row.auto(pWidth) || !row.auto(pMinWidth) // the grid says how wide it is
	if row.pushes() {
		switch row.own[pJustify] {
		case "end", "center", "right", "flex-end":
			// Columns that are wider than the grid start before it, where a mail app may not show them.
			all, before, own, exact := -gap, 0.0, 0.0, gap == row.gap(pGapX)
			w.spare(depth, func() {
				list := w.holding(n.Parent, row, depth-1, row.wide)
				plain := len(list) > 0 && w.turns(n.Parent, row, len(list)).plain
				from, to, known := w.lines(n, c, n.Parent, row, len(list))
				exact = exact && plain && known && to > from
				for i, t := range list {
					if all += gap; plain || !t.soft {
						all += t.firm
					}
					exact = exact && t.firm >= t.high && !t.soft && !t.line && !t.rest && !t.fr
					if exact && i < from {
						before += t.firm + gap
					} else if exact && i < to {
						own += t.firm
					}
					if exact && i > from && i < to {
						own += gap
					}
				}
			})
			if all <= row.wide+edgeRoom {
				return
			}
			over := all - row.wide
			if row.own[pJustify] == "center" {
				over /= 2
			}
			if exact && w.shownIn(n, c, depth, before-over, own, row.wide) {
				return // this box is where it can be seen
			}
			w.removed = true
		}
		return
	}
	if !stretches(c.own[pJustifySelf]) || !stretches(row.own[pJustifyItems]) {
		return
	}
	at, end, more, last, sure := 0.0, infinite, infinite, infinite, true
	soft, softSure := 0.0, true // the same with the widths that go by the grid or by the text
	w.spare(depth, func() {
		list := w.holding(n.Parent, row, depth-1, row.wide)
		from, to, known := w.lines(n, c, n.Parent, row, len(list))
		if len(list) == 0 || !known || to <= from || !w.m.pay(1+from/8) {
			return
		}
		wider := row.gap(pGapX) - gap // the room between two columns can be more than is sure
		known = !row.opaque(pGapX) && !asksWindow(row.own[pGapX])
		exact := known
		// A width that goes by the grid or by the text counts only where each box has its own
		// place in turn.
		plain := w.turns(n.Parent, row, len(list)).plain
		for _, t := range list[:from] {
			at, soft = at+gap, soft+gap
			if soft += t.firm; !t.soft {
				at += t.firm
			} else if !t.line {
				at += t.word // a word is as wide in each window
			}
			exact = exact && !t.rest && !t.holds && !t.words // else it is as wide as what is in it
		}
		if !plain {
			soft = at
		}
		end = list[to-1].end
		for _, t := range list[:to] {
			softSure = softSure && t.firm >= t.high && !t.line
			if sure = sure && softSure && !t.soft; t.line {
				end = infinite
			}
		}
		// How much further to the right it can start is known after columns with a size, and in
		// a grid of sizes and parts of the room that is left.
		if most, ok := startMost(list, from, gap+wider, row.wide); known && ok && named {
			far, _ := startMost(list, to, gap+wider, row.wide)
			more, last = max(0, most-at), far-gap-wider
		} else if from > 0 && exact {
			more, last = max(0, list[from-1].end+gap-at)+wider*float64(from), end+wider*float64(to-1)
		} else if sure && known {
			more, last = wider*float64(from), end
		}
		sure = sure && known
	})
	// Such a width counts only for a box that starts past the edge with it, which keeps the
	// room it had. A box that is partly before the edge is read as without it.
	if f := &w.flow; soft > at && f.cut.right < infinite && f.left+soft >= f.cut.right {
		c.colX = soft
		return
	}
	// It starts at least that far in, and ends no further in than its columns do. In columns that
	// can be narrower, or with a size of its own that goes by them, it ends where it did. A box
	// that can be wider than its columns keeps the room it had.
	c.colX = at
	if at <= 0 || !c.auto(pWidth) && !strings.Contains(c.own[pWidth], "%") {
		return
	}
	least := 0.0
	if !c.auto(pMinWidth) {
		v, ok := c.size(pMinWidth)
		if !ok {
			return
		}
		least = v
	}
	if !c.auto(pWidth) || least > 0 || row.between() {
		end = infinite // the room between the columns can put its own further to the right
	}
	for _, p := range []prop{pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
		v, margin := c.own[p], p == pMarginLeft || p == pMarginRight
		if margin && (strings.ContainsAny(v, "-(") || c.opaque(p)) {
			return // it can be less than none
		}
		if v == "auto" || strings.ContainsAny(v, "%(") || c.opaque(p) {
			end = infinite
		}
	}
	wide := max(least, c.wide-at)
	if room := end - at; end < infinite {
		fits := max(0, room-c.margins(room)-c.pad(pPadLeft)-c.pad(pPadRight))
		switch {
		case sure && more <= 0:
			wide = fits
		case sure: // but the room between the columns is not
			if w.plainIn(n, c, depth) {
				wide, c.colMore, c.colEnd = fits, more, last
			}
		case more < infinite && (fits < wide || named) && w.plainIn(n, c, depth):
			// Its start is only the least there is. So it is narrower for what is at its right, and
			// what is at its left or in the middle of it can be further to the right. A grid that
			// does not say how wide it is has the room it is given, and is read as before.
			wide, c.colMore, c.colEnd = min(wide, fits), more, last
		case fits < wide && c.push() == 1 && w.plainIn(n, c, depth):
			// Text at its right side ends where its columns do. What is in the middle of a box in
			// it stays where it was.
			wide, c.colMore, c.colEnd = fits, wide-fits, at+wide
		}
	}
	if wide < c.wide {
		c.wide, c.slim = wide, min(c.slim, wide)
	}
}

// startMost is how far from the start of a grid the column from starts at most, when each
// column has one size, a size that it has at most, or a part of the room that the others
// leave, or when columns as wide as what is in them take that room. gap is between two columns
// and room is how wide the grid is. A part of the room counts as no wider than that: a word
// that does not fit in it is not looked at.
func startMost(list []track, from int, gap, room float64) (at float64, ok bool) {
	parts, free, soft, left, lows := 0.0, 0.0, 0, room-gap*float64(len(list)-1), 0.0
	for _, t := range list {
		switch {
		case t.fr:
			parts += t.part
		case t.rest && !t.words:
			free++
			left -= t.low
			lows += t.low
		case !t.rest && (t.holds || t.words) && t.high < infinite && t.high >= t.held*3/2:
			soft++ // it is as wide as what is in it, up to a size
			left -= t.high
		case t.rest || t.holds || t.words || max(t.low, t.least) < t.high || t.high >= infinite:
			return 0, false
		default:
			left -= t.high
		}
	}
	if free > 0 && parts > 0 {
		return 0, false // the room is shared in a way not worked out
	}
	before, most, after := 0.0, 0.0, lows
	for _, t := range list[:from] {
		size := t.high
		switch {
		case t.fr:
			size = max(t.low, t.least, max(0, left)*t.part/max(parts, 1))
		case t.rest:
			before++
			if t.all >= infinite {
				return 0, false
			}
			most += max(t.low, t.least, t.all)
			after -= t.low
			size = 0
		}
		at += size + gap
	}
	if before > 0 {
		// Such columns share the room that all of them leave. Those before are widest when what
		// is in them is as wide as it can be and the later ones hold as little as they can.
		at += most + max(0, left+lows-after-most)*before/free
	}
	return at, from > 0 && (parts > 0 || free > 0 || soft > 0) && room < infinite
}

// inRows puts the box n in a grid no higher up than the rows before its own are high for sure,
// when its row is known. n has the style c and stands at depth.
func (w *walker) inRows(n *html.Node, c *computed, depth int) {
	row := w.styles[depth-1]
	rows := row.own[pGridRows]
	if r := &w.reread; r.boxes != nil && r.low != nil && *r.low {
		return
	}
	if n.Parent == nil || rows == "" || len(rows) > longTracks || c.outOfFlow() || c.maybe != nil || row.maybe != nil || row.vertical ||
		row.strange() || !row.auto(pHeight) || !row.auto(pMaxHeight) && row.own[pMaxHeight] != "none" || row.own[pShape] != "" ||
		strings.Contains(row.own[pDisplay], "inline") || strings.Contains(row.own[pGridTracks], "auto-fi") || w.sheet.widens {
		return
	}
	if row.outOfFlow() || depth > 1 && w.styles[depth-2].kids != kidsFlow {
		return // the box around the grid can make it higher, and its rows with it
	}
	at, lines := 0, true
	var sum *rowSum
	w.spare(depth, func() {
		if sum = w.rowSum(n.Parent, row, rows); sum == nil || sum.count == 0 || !w.m.pay(1) {
			return
		}
		count := sum.count
		if t := w.turns(n.Parent, row, count); !t.moved && !t.loose && t.plain {
			at = t.rows[n]
		}
		if at == 0 || count == 1 {
			return
		}
		// Beside other columns, how many lines its text takes is known when it is one.
		lines = false
		list := w.holding(n.Parent, row, depth-1, row.wide)
		from, to, known := w.lines(n, c, n.Parent, row, len(list))
		if !known || to != from+1 {
			return
		}
		if t := list[from]; t.firm < t.high || t.soft || t.line || t.rest || t.fr || t.firm <= 0 {
			return
		}
		f, ok := w.itemFit(n, c, row, depth-1, fitItem)
		lines = ok && f.most*wrapRoom+1 <= list[from].firm
	})
	if at > 0 {
		c.rowY = sum.high[min(at, len(sum.high)-1)]
		c.rowSet, c.rowLeast = lines && at <= sum.set, at == 1 && sum.least
	}
}

// rowSum is what the rows of a grid come to. It is the same for each box in the grid.
type rowSum struct {
	count int       // how many columns the grid has, or 0 when that is not known
	high  []float64 // how high the first rows are at least: see rowSums
	set   int       // see rowsSet
	least bool
}

// rowSum reads the columns and the rows of the grid rowNode once. The grid has the style row and
// names its rows in raw. It is nil when there are no steps left for that.
func (w *walker) rowSum(rowNode *html.Node, row *computed, raw string) *rowSum {
	if s, ok := w.sizes.rows[rowNode]; ok {
		return s
	}
	w.sizes.rows[rowNode] = nil
	tracks := row.own[pGridTracks]
	if !w.m.pay(1 + (len(raw)+len(tracks))/8) {
		return nil
	}
	s := &rowSum{count: 1}
	if tracks != "" {
		s.count = len(tracksOf(row, row.wide, true))
	}
	if s.count > 0 {
		boxes := 0 // there are no more rows to look at than boxes
		for ch := rowNode.FirstChild; ch != nil && boxes < maxColumns; ch = ch.NextSibling {
			if ch.Type == html.ElementNode {
				boxes++
			}
		}
		s.high = rowSums(raw, row, boxes)
		s.set, s.least = rowsSet(raw, row)
	}
	if !w.m.pay((s.count + len(s.high)) / 8) {
		return nil
	}
	w.sizes.rows[rowNode] = s
	return s
}

// rowsSet is how many of the first rows that a grid with the style c names in raw have one
// height that is known, so the next row starts right after them. least is true when the first
// row has that height or the height of what is in it, if that is more.
func rowsSet(raw string, c *computed) (set int, least bool) {
	if strings.ContainsAny(raw, "[%") || c.fontUnknown || c.remUnknown || c.fontBy != (rates{}) || c.gap(pGapY) != 0 ||
		c.own[pGapY] != "" && c.own[pGapY] != "0" && c.own[pGapY] != "0px" && c.own[pGapY] != "normal" {
		return 0, false
	}
	known := func(raw string) bool {
		if strings.Contains(raw, "(") || asksWindow(raw) || isOpaque(raw) {
			return false
		}
		l, ok := evalLength(raw, lenCtx{c.font, 0, c.rem, c.win})
		return ok && !l.unitless && l.v > 0
	}
	all, open := 0.0, true // open while each row so far has such a height
	for _, raw := range cssWords(raw, "") {
		times, list := 1.0, []string{raw}
		if in, is := strings.CutPrefix(raw, "repeat("); is {
			count, rest, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			n, ok := wholeNumber(cssTrim(count))
			if !ok || n < 1 {
				return 0, false
			}
			times, list = n, cssWords(rest, "")
		}
		if len(list) == 0 {
			continue
		}
		if in, is := strings.CutPrefix(list[0], "minmax("); is && all == 0 {
			low, high, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			least = cssTrim(high) == "auto" && known(cssTrim(low))
		}
		if all += times * float64(len(list)); all > maxColumns {
			return 0, false
		}
		first := 0
		for open && first < len(list) && known(list[first]) {
			first++
		}
		if open = open && first == len(list); open {
			first *= int(times)
		}
		set += first
	}
	return set, least
}

// shownIn is true when what is in the box n of a grid is between the sides of the grid for
// sure. Its columns start at and are wide, all of them are sizes that are known, and the grid
// is room wide. n has the style c and stands at depth.
func (w *walker) shownIn(n *html.Node, c *computed, depth int, at, wide, room float64) bool {
	if at >= -edgeRoom && at+wide <= room+edgeRoom {
		return true
	}
	if !stretches(c.own[pJustifySelf]) || !stretches(w.styles[depth-1].own[pJustifyItems]) || !c.auto(pWidth) || !c.auto(pMinWidth) ||
		!c.auto(pMaxWidth) && c.own[pMaxWidth] != "none" || c.kids != kidsFlow || c.indentPart != "" || c.lastLine || c.indented ||
		w.adds(n, c) {
		return false
	}
	for _, p := range []prop{pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
		if c.own[p] != "" {
			return false
		}
	}
	one := true // it is one word
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.TextNode {
			return false // only plain text is where the way it is set says
		}
		one = one && ch == n.FirstChild && !strings.ContainsAny(strings.Trim(ch.Data, cssSpaces), cssSpaces)
	}
	f, ok := unfit, false
	if !w.spare(depth, func() { f, ok = w.itemFit(n, c, w.styles[depth-1], depth-1, fitItem) }) || !ok || w.m.spent || f.most >= infinite {
		return false
	}
	switch c.push() {
	case 0:
		// One word counts as shown when its middle is.
		return at >= -edgeRoom && (at+f.most <= room+edgeRoom || one && at+f.most/2 <= room)
	case 1:
		return at+wide <= room+edgeRoom && at+wide-f.most >= -edgeRoom
	}
	return false
}

// pushes is true for a grid that can put its columns before its start.
func (c *computed) pushes() bool {
	switch v := c.own[pJustify]; v {
	case "", "normal", "stretch", "start", "left", "flex-start", "space-between":
		return false
	}
	return true
}

// between is true for a grid that puts the room its columns leave between them.
func (c *computed) between() bool { return c.own[pJustify] == "space-between" }

// plainParts is how many boxes plainIn looks at in one box of a grid.
const plainParts = 64

// plainIn is true when all that is in the box n of a grid is text in boxes that are as wide as
// the room they have: then only the way the text is set says where in n it is. n has the style
// c and stands at depth.
func (w *walker) plainIn(n *html.Node, c *computed, depth int) (plain bool) {
	left := plainParts
	var in func(n *html.Node, c *computed, depth int) bool
	in = func(n *html.Node, c *computed, depth int) bool {
		if depth > maxDepth || c.kids != kidsFlow || c.indentPart != "" || c.maybe != nil {
			return false
		}
		if w.adds(n, c) {
			return false
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != html.ElementNode || ch.Data == "br" && ch.Namespace == "" {
				continue
			}
			if left--; left < 0 || !wordTags[ch.Data] || ch.Namespace != "" || !w.m.read(ch) || !w.m.pay(1) || w.gone[ch] {
				return false
			}
			s, own, hide := w.style(ch, c, nil)
			if len(own) > 0 || hide || s.outOfFlow() || s.floats() || s.strange() || !s.stays() || !s.auto(pWidth) ||
				!s.auto(pMinWidth) || !s.auto(pMaxWidth) && s.own[pMaxWidth] != "none" || partOf(ch.Data, s.own[pDisplay]) != partNone {
				return false
			}
			switch s.own[pDisplay] {
			case "", "block", "inline":
			default:
				return false
			}
			for _, p := range []prop{pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
				if v := s.own[p]; v == "auto" || strings.ContainsAny(v, "%(") || s.opaque(p) {
					return false
				}
			}
			if !in(ch, &s, depth+1) {
				return false
			}
		}
		return true
	}
	w.spare(depth, func() { plain = in(n, c, depth) })
	return plain && !w.m.spent
}

// still is true when the lengths to the side of a box do not change with the window.
func (c *computed) still() bool {
	for _, p := range []prop{pWidth, pMinWidth, pMaxWidth, pBasis, pMarginLeft, pMarginRight, pPadLeft, pPadRight} {
		if asksWindow(c.own[p]) {
			return false
		}
	}
	return !c.fontUnknown && c.fontBy == (rates{})
}

// rows is the sizes of the rows of a grid with the style c: the set ones, or else the one for
// the others.
func (c *computed) rows() string {
	if v := c.own[pGridRows]; v != "" {
		return v
	}
	return c.own[pGridMore]
}

// rowsThere is how many rows a grid at n with the style c has at most, when that is fewer than
// the sizes its grid-auto-rows names, else 0. Named areas can make more rows than there are parts,
// and so can a part that names its own row, one whose boxes stand in the grid themselves, and one
// with a style that is not the same in each window.
func (w *walker) rowsThere(n *html.Node, c *computed) int {
	if !c.grid() || c.own[pGridRows] != "" || c.own[pGridAreas] != "" || !strings.Contains(c.own[pGridMore], " ") || len(c.own[pGridMore]) > longTracks {
		return 0
	}
	if c.maybe != nil || c.moves() { // its rows can be others, or a part can be before its row
		return 0
	}
	sizes, rows := len(cssWords(c.own[pGridMore], "")), 0
	if w.adds(n, c) {
		rows = 2
	}
	for ch := n.FirstChild; ch != nil && rows < sizes; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			if strings.Trim(ch.Data, cssSpaces) != "" {
				rows++
			}
		case html.ElementNode:
			if !w.m.read(ch) || !w.m.pay(1) {
				return 0
			}
			if in, own, _ := w.style(ch, c, nil); in.own[pGridRow] != "" || in.own[pDisplay] == "contents" || len(own) > 0 || ch.Data == "slot" || in.own[pAlignSelf] != "" {
				return 0
			}
			rows++
		}
	}
	if rows >= sizes {
		return 0
	}
	return max(rows, 1)
}

// adds is true when a rule can add a box before or after what is in n, also a rule that is
// only for some windows.
func (w *walker) adds(n *html.Node, c *computed) bool {
	was, any := w.added, false
	before, after := w.addedBoxes(n, c)
	w.added = was
	if before.present || before.unsure || after.present || after.unsure {
		return true
	}
	if !w.sheet.hasAdded {
		return false
	}
	w.sheet.added.each(n, func(list []addedRule) {
		for _, ar := range list {
			any = any || !w.m.pay(1) || w.m.matches(ar.s, n)
		}
	})
	return any
}

// rowsHigh is how high the rows are at least that a grid with the style c names in raw. A row
// without a least height of its own counts as none.
func rowsHigh(raw string, c *computed, most int) (px float64) {
	if strings.Contains(raw, "[") || len(raw) > longTracks {
		return 0
	}
	if strings.Contains(c.own[pDisplay], "inline") { // the line it is on goes by its first row
		px, _ = explicitGridRowsH(raw, c)
		return px
	}
	left := maxColumns
	if most > 0 {
		left = min(left, most)
	}
	high := rowSums(raw, c, left)
	return high[len(high)-1]
}

// rowSums is how high no row, the first row, the first two rows and so on are at least, as for
// rowsHigh, up to most rows.
func rowSums(raw string, c *computed, most int) []float64 {
	px, high := 0.0, []float64{0}
	if strings.Contains(raw, "[") {
		return high
	}
	bad := false
	length := func(raw string) float64 {
		if raw == "auto" || raw == "min-content" || raw == "max-content" || strings.HasSuffix(raw, "fr") ||
			strings.HasPrefix(raw, "fit-content(") {
			return 0
		}
		l, ok := evalLength(raw, lenCtx{c.font, 0, c.rem, c.win})
		if bad = bad || !ok || l.unitless && l.v != 0; bad || l.v < 0 || strings.Contains(raw, "%") || asksWindow(raw) {
			return 0
		}
		return l.v
	}
	one := func(raw string) float64 {
		if in, is := strings.CutPrefix(raw, "minmax("); is { // a grid without a height gives each row its most
			low, high, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			if c.own[pShape] != "" { // but one with a shape has a height
				high = low
			}
			return max(length(cssTrim(low)), length(cssTrim(high)))
		}
		return length(raw)
	}
	for _, raw := range cssWords(raw, "") {
		times, list := 1.0, []string{raw}
		if in, is := strings.CutPrefix(raw, "repeat("); is {
			count, rest, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			n, ok := wholeNumber(cssTrim(count))
			if !ok || n < 1 {
				continue // as many as there is room for
			}
			times, list = n, cssWords(rest, "")
		}
		sizes := make([]float64, len(list)) // each is read once, also when there are many of it
		for i := range int(min(times, maxColumns)) {
			for j, raw := range list {
				if len(high) > most {
					return high
				}
				if i == 0 {
					sizes[j] = one(raw)
				}
				if i == 0 || !bad {
					px += sizes[j]
				}
				high = append(high, px)
			}
		}
	}
	if bad {
		high[len(high)-1] = 0 // a list with a size that is none is not read
	}
	return high
}

// held makes a box that cuts no higher than the set height of the row or grid it is in, when
// it gets no more than that. c is its style and it stands at depth.
func (w *walker) held(c *computed, depth int) {
	box := w.styles[depth-1]
	if box.kids == kidsFlow || c.outOfFlow() || c.maybe != nil || box.maybe != nil || !c.stays() || !c.auto(pHeight) ||
		c.own[pShape] != "" || c.own[pZoom] != "" || box.own[pZoom] != "" || c.ordered() {
		return
	}
	least := 0.0 // it is no lower than its least height
	if v, ok := c.size(pMinHeight); !c.auto(pMinHeight) {
		if raw := c.own[pMinHeight]; !ok || strings.Contains(raw, "%") || asksWindow(raw) || c.fontUnknown || c.fontBy != (rates{}) {
			return
		}
		if v > 0 {
			least = v + c.pad(pPadTop) + c.pad(pPadBottom) + c.rims.top + c.rims.bottom
		}
	}
	for _, p := range []prop{pMarginTop, pMarginBottom} { // a margin can put it past the box
		if raw := c.own[p]; raw == "auto" || strings.ContainsAny(raw, "-(") {
			return
		}
	}
	if _, set := box.size(pHeight); !set || asksWindow(box.own[pHeight]) || box.minH != box.maxH || box.fontUnknown || box.fontBy != (rates{}) {
		return
	}
	high := max(0, box.maxH-box.pad(pPadTop)-box.pad(pPadBottom))
	x, y := c.own[pOverflowX], c.own[pOverflowY]
	if !c.hard(pOverflowY) && !((clipping(x) || clipping(y)) && high < scrollable) {
		return
	}
	align := c.own[pAlignSelf]
	if align == "" || align == "auto" {
		align = box.own[pAlignItems]
	}
	switch {
	case box.kids == kidsRow: // as high as the row
		if box.flexWraps() || !stretches(align) {
			return
		}
	case box.grid(): // its row has what the others leave
		if rows := box.rows(); box.manyColumns() || !stretches(align) || !c.scrollBox() || len(rows) > longTracks ||
			!w.m.pay(1+len(rows)/32) || !looseRows(rows) {
			return
		}
	default: // a column takes from it what does not fit
		if box.flexWraps() || !c.scrollBox() || ratio(c.own[pShrink], 1) <= 0 {
			return
		}
	}
	if high = max(high, least); high < c.clipH {
		c.clipH, c.clipHBy = high, rates{}
	}
}

// looseRows is true when no row that raw names for a grid has a height of its own.
func looseRows(raw string) bool {
	for _, raw := range cssWords(raw, "") {
		if in, is := strings.CutPrefix(raw, "minmax("); is {
			low, high, _ := strings.Cut(strings.TrimSuffix(in, ")"), ",")
			if low = cssTrim(low); low != "auto" && low != "0" && low != "0px" {
				return false
			}
			raw = cssTrim(high)
		}
		if raw != "auto" && !strings.HasSuffix(raw, "fr") {
			return false
		}
	}
	return true
}

// lines is which columns of a grid with that many n is in: from the first one to the one
// before to. ok is false when that is not known.
func (w *walker) lines(n *html.Node, c *computed, rowNode *html.Node, row *computed, count int) (from, to int, ok bool) {
	from, span, auto, ok := placeOf(c, count)
	if ok && auto {
		from = w.turns(rowNode, row, count).at(n)
	}
	return from, from + span, ok && from >= 0 && from+span <= count
}

// placeOf is the column where a box with the style c starts in a grid with that many, and how
// many it is over. auto is true when it is put where there is room.
func placeOf(c *computed, count int) (from, span int, auto, ok bool) {
	line := func(p prop) (at, span int, ok bool) {
		v := c.own[p]
		if v == "" || v == "auto" {
			return -1, 1, true
		}
		over := false
		if in, is := strings.CutPrefix(v, "span "); is {
			v, over = cssTrim(in), true
		}
		f, ok := wholeNumber(v)
		if !ok || f == 0 || math.Abs(f) > float64(count+1) || over && f < 0 {
			return 0, 0, false
		}
		if over {
			return -1, int(f), true
		}
		if f < 0 {
			f += float64(count + 2)
		}
		return int(f) - 1, 1, true
	}
	a, over, ok := line(pGridStart)
	b, more, also := line(pGridEnd)
	switch {
	case !ok || !also:
		return 0, 0, false, false
	case a < 0 && b < 0:
		if over == 1 && c.own[pGridStart] != "span 1" {
			over = more
		}
		return 0, over, true, over <= count
	case a < 0:
		return b - over, over, false, b >= over
	case b < 0:
		return a, more, false, a+more <= count
	case a == b:
		return a, 1, false, a < count
	}
	return min(a, b), max(a, b) - min(a, b), false, true
}

// turns is where the boxes in a grid are put.
type turns struct {
	places map[*html.Node]int // the first column of each
	rows   map[*html.Node]int // the row of each, as far as that is known
	loose  bool               // text or an added box stands between them
	plain  bool               // each takes the next place, and none is put to a side of it
	moved  bool               // one of them can have another place
}

// at is the first column n is in. It is below 0 when that is not known.
func (t *turns) at(n *html.Node) int {
	if i, ok := t.places[n]; ok && !t.moved && !t.loose {
		return i
	}
	return -1
}

// turns reads the boxes in rowNode, which has the style row and count columns.
func (w *walker) turns(rowNode *html.Node, row *computed, count int) *turns {
	if t := w.sizes.order[rowNode]; t != nil {
		return t
	}
	t := &turns{places: map[*html.Node]int{}, rows: map[*html.Node]int{}}
	w.sizes.order[rowNode] = t
	line, lined := 0, row.own[pGridFlow] == "" // the row of the last box, while that is known
	before, after := w.addedBoxes(rowNode, row)
	t.loose = before.present || before.unsure || after.present || after.unsure
	t.plain = stretches(row.own[pAlignItems]) && stretches(row.own[pJustifyItems]) && row.own[pAlignContent] == ""
	next := 0 // the column after the last box
	for ch := rowNode.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			t.loose = t.loose || strings.Trim(ch.Data, cssSpaces) != ""
		case html.ElementNode:
			if !w.m.read(ch) || !w.m.pay(1) || w.gone[ch] {
				continue
			}
			if !wordTags[ch.Data] && !pictures[ch.Data] && ch.Data != "table" {
				t.moved = true // it may have no box
			}
			in, own, hide := w.style(ch, row, nil)
			if in.own[pDisplay] == "none" || in.outOfFlow() {
				t.moved = t.moved || len(own) > 0
				continue
			}
			at, span, auto, ok := placeOf(&in, count)
			if auto && (next+span > count) {
				at = 0
				line++
			} else if auto {
				at = next
			}
			next = at + span
			t.places[ch] = at
			order := in.own[pOrder]
			t.moved = t.moved || !ok || len(own) > 0 || hide || in.own[pGridRow] != "" || order != "" && order != "0" ||
				in.own[pDisplay] == "contents" || ch.Data == "dialog"
			t.plain = t.plain && auto && span == 1 && stretches(in.own[pAlignSelf]) && stretches(in.own[pJustifySelf])
			if lined = lined && auto && span == 1 && !t.moved && !t.loose; lined {
				t.rows[ch] = line
			}
		}
	}
	t.moved = t.moved || w.m.spent
	return t
}

// longRun is how wide the longest run of letters and digits in s is for sure, with the style c.
// With nowrap or line a space does not end the run.
func (c *computed) longRun(s string, line bool) (px float64) {
	set := c.inTable()
	run, from := 0.0, 0
	end := func(to int) {
		if from < to && set != 0 && !strings.Contains(s[from:to], " ") {
			var e extent
			if _, known := c.widths(s[from:to], 0, true, set, &e); known == to-from {
				run = max(run, e.lo)
			}
		}
		px, run, from = max(px, run), 0, to+1
	}
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			run += c.typeface.least(runeWidth(r))*c.font + c.spacing
		case r == ' ' && (c.nowrap || line) && run > 0 && i+1 < len(s) && s[i+1] != ' ':
			run += c.font / 4
		default:
			end(i)
		}
	}
	end(len(s))
	return px
}

// sharer is a box that shares the room of a flex row with others, or a column of a grid.
type sharer struct {
	least, base float64 // how wide it is at least, and before the room that is left is shared
	part        float64 // its part of that room
}

// shareOut is how much of the room px that is left one part gets when list shares it.
func shareOut(list []sharer, px float64) float64 {
	parts := 0.0
	for _, s := range list {
		px -= s.base
		parts += s.part
	}
	kept := make([]bool, len(list))
	for range list {
		one, again := px/max(1, parts), false
		for i, s := range list {
			if !kept[i] && s.least > s.base+s.part*one {
				kept[i], again = true, true
				px, parts = px+s.base-s.least, parts-s.part
			}
		}
		if !again {
			break
		}
	}
	return px / max(1, parts)
}

// lineIn is how wide a box that is as wide as what is in it is at least, with its margins, when it
// has room px. It is as wide as its text on one line when there is room for that.
func (f fit) lineIn(room float64) float64 {
	px := min(f.most, max(room, f.least))
	return max(f.least, px-min(px, max(0, px-f.low, f.less-(f.most-px))))
}

// shareWide is how wide box n is at least, with its margins, in a flex row or a grid that gives it
// a part of its room. f is how wide it is for what is in it, and wide is how wide the row is at least.
// That is sure only for a box that stands where the row starts and does not grow or shrink.
func (w *walker) shareWide(n *html.Node, c *computed, f fit, depth int, wide float64) (px float64, is widthIs) {
	rowNode, row := n.Parent, w.styles[depth-1]
	if row.strange() || row.maybe != nil || c.maybe != nil || row.own[pOldBox] != "" || row.opaque(pGapX) || row.opaque(pJustify) {
		return 0, widthUnsure
	}
	if shape, known := c.shape(); shape != 0 || !known { // its height can say how wide it is
		return 0, widthUnsure
	}
	if row.grid() {
		return w.columnWide(n, c, f, depth, wide)
	}
	sure := c.auto(pMinWidth) && c.auto(pMaxWidth) && !row.rtl && row.push() == 0 &&
		!strings.Contains(row.own[pFlexWrap], "reverse") &&
		(row.own[pFlexDirection] == "" || row.own[pFlexDirection] == "row")
	before, after := w.addedBoxes(rowNode, row)
	if before.present || before.unsure || after.present || after.unsure {
		return 0, widthUnsure
	}
	var list []sharer
	own, left, lost := -1, wide, wide == 0
	for ch := rowNode.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		if ch.Type == html.TextNode && strings.Trim(ch.Data, cssSpaces) != "" {
			lost, sure = true, false
		}
		if ch.Type != html.ElementNode {
			continue
		}
		in, there := w.styled(ch, row)
		if !there {
			continue
		}
		g, known := w.itemFit(ch, &in, row, depth-1, fitItem)
		grow, ok := in.factor(pGrow, 0)
		lost = lost || !known || !ok || grow < 0 || g.most >= infinite && ch != n
		if order := in.own[pOrder]; order != "" && order != "0" || in.own[pDisplay] == "contents" {
			sure = false
		}
		margins := in.pad(pMarginLeft) + in.pad(pMarginRight)
		s, from := sharer{g.least, g.most, grow}, pBasis
		if in.auto(pBasis) {
			from = pWidth
		}
		v, state := in.px(from, wide)
		if sized := !in.auto(from) && in.own[from] != "content"; sized && state == lenKnown {
			s.base = in.boxOf(ch.Data, v, in.padsIn(wide)) + margins
		} else if state, lost = lenNone, lost || sized; ch == n {
			s.base = f.lineIn(infinite)
		}
		if ch == n {
			own = len(list)
			shrink, ok := in.factor(pShrink, 1)
			sure = sure && ok && shrink == 0 && grow == 0 && own == 0 && s.base >= 2*f.least && state == lenKnown
			if ok && shrink == 0 {
				s.least = s.base
			} else if s.least = f.least; !in.auto(pMinWidth) || in.scrollBox() {
				s.least = min(s.least, g.least)
			}
		}
		if len(list) > 0 {
			left -= row.gap(pGapX)
		}
		list = append(list, s)
	}
	if own < 0 || w.m.spent {
		return 0, widthUnsure
	}
	if px = list[own].least; !lost {
		px = max(px, rowPart(list, own, left, row.flexWraps()))
	}
	if c.own[pMaxWidth] != "" {
		v, state := c.px(pMaxWidth, wide)
		if state != lenKnown {
			return 0, widthUnsure
		}
		px = min(px, c.boxOf(n.Data, v, c.padsIn(wide))+c.pad(pMarginLeft)+c.pad(pMarginRight))
	}
	if sure {
		return px, widthKnown
	}
	return px, widthUnsure
}

// rowPart is how wide box own of list is in a flex row that leaves them px together.
func rowPart(list []sharer, own int, px float64, wraps bool) float64 {
	s, one := list[own], shareOut(list, px)
	if one >= 0 || wraps {
		return s.base + s.part*max(0, one)
	}
	for i, o := range list {
		if i != own {
			px -= max(o.base, o.least)
		}
	}
	return min(s.base, px)
}

// columnWide is shareWide for a grid.
func (w *walker) columnWide(n *html.Node, c *computed, f fit, depth int, wide float64) (px float64, is widthIs) {
	rowNode, row := n.Parent, w.styles[depth-1]
	list := w.holding(rowNode, row, depth-1, row.wide)
	from, to, known := w.lines(n, c, rowNode, row, len(list))
	if len(list) == 0 {
		return max(f.least, fillLeast(row)), widthUnsure
	}
	if !known || to <= from || !w.m.pay(1+len(list)/8) {
		return 0, widthUnsure
	}
	gap := row.gap(pGapX)
	left := wide - gap*float64(len(list)-1) // what the columns have that take what is left
	var parts []sharer
	most := func(t track) float64 {
		switch {
		case t.line:
			return max(t.all, t.least)
		case t.rest && !t.holds:
			return infinite
		case t.rest:
			return max(t.all, t.low, t.least)
		case t.words:
			return max(t.held, t.low)
		}
		return max(t.high, t.low)
	}
	fills := 0 // how many columns are as wide as what is in them, and wider when there is room
	for _, t := range list {
		if t.fr {
			s := sharer{t.low, 0, t.part}
			if t.holds {
				s.least = max(s.least, t.held)
			}
			parts = append(parts, s)
			continue
		}
		left -= most(t)
		if t.rest && !t.line {
			fills++
		}
	}
	one := max(0, shareOut(parts, left))
	alone := to == from+1
	between := strings.HasSuffix(row.own[pJustify], "space-between")
	sure := from == 0 && !row.rtl && pushOf(row.own[pJustify], false) == 0 && (between || !strings.Contains(row.own[pJustify], "space-")) && c.auto(pWidth) && c.auto(pMinWidth) && c.auto(pMaxWidth)
	holds := true
	for _, t := range list[from:to] {
		holds, sure = holds && t.holds, sure && !t.fr && !t.rest && !t.words && !t.share && t.low == t.high
		own := f.least
		if !alone {
			own = 0
		}
		switch {
		case t.fr:
			if px += max(t.low, t.part*one); alone && t.holds {
				px = max(px, own)
			}
		case t.rest || t.words:
			room := left + most(t)
			if t.words {
				px += max(t.low, own)
			} else if t.line {
				px += max(t.low, f.lineIn(room))
			} else if own = max(t.low, own); len(parts) == 0 && stretches(row.own[pJustify]) && room < infinite {
				part := 1 / float64(fills)
				px += max(own, own*(1-part)+room*part)
			} else if alone && room < infinite {
				px += max(own, f.lineIn(room))
			} else {
				px += own
			}
		default:
			px += t.low
		}
	}
	px += gap * float64(to-from-1)
	if holds {
		px = max(px, f.least)
	}
	if !c.auto(pWidth) {
		margins := c.pad(pMarginLeft) + c.pad(pMarginRight)
		if v, state := c.px(pWidth, max(0, px-margins)); state == lenKnown {
			px = c.boxOf(n.Data, v, c.padsIn(px)) + margins
		}
	}
	if sure {
		return px, widthKnown
	}
	return px, widthUnsure
}

// fillLeast is how wide a column is at least in a grid that has as many as there is room for.
func fillLeast(row *computed) float64 {
	in, is := strings.CutPrefix(row.own[pGridTracks], "repeat(auto-fi")
	if _, rest, ok := strings.Cut(strings.TrimSuffix(in, ")"), ","); is && ok && len(cssWords(rest, "")) == 1 {
		if t, ok := trackOf(cssTrim(rest), row, row.wide); ok && row.own[pGridFlow] == "" {
			return t.low
		}
	}
	return 0
}
