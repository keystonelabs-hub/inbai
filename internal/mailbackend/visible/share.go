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
			px, there := w.needs(ch, row, room)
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
	}
	return max(px, pads) + margins, true
}

// track is a column of a grid: at least low wide, and at most high.
type track struct {
	low, high float64
	part      float64 // its part of the room that is left, in fr
	fr        bool    // it takes only that part
	rest      bool    // it can take the room that is left, whatever high is
	holds     bool    // it is at least held wide
	words     bool    // it can grow to held
	share     bool    // it is wider where the grid is
	held      float64 // how wide the boxes in it can make it: see holding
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
			t.rest = true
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
		return ok && !c.remUnknown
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

// tracksOf reads the columns of a grid with the style c, which has room.
func tracksOf(c *computed, room float64) []track {
	var out []track
	add := func(list []string) bool {
		for _, raw := range list {
			t, ok := trackOf(raw, c, room)
			if out = append(out, t); !ok || len(out) > maxColumns {
				return false
			}
		}
		return true
	}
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
		for range int(times) {
			if !add(list) {
				return nil
			}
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
	list := tracksOf(row, room)
	if len(list) == 0 || !w.m.pay(len(list)) {
		return nil
	}
	hold := func(from, to int, px float64) {
		if w.m.pay(1 + (to-from)/8) {
			for i := from; i < to; i++ {
				list[i].held = max(list[i].held, px)
			}
		}
	}
	any, kind := false, fitItem
	for _, t := range list {
		if any = any || t.holds || t.words; t.words {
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
		if !known {
			from, to = 0, len(list)
		}
		if !ok {
			f = unfit
		}
		hold(from, to, f.least)
	}
	if any && w.turns(rowNode, row, len(list)).loose {
		// The boxes are in it already: this is for the text and the added boxes.
		hold(0, len(list), w.itemsFit(rowNode, row, depth, fitItem).least)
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
	loose  bool               // text or an added box stands between them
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
	t := &turns{places: map[*html.Node]int{}}
	w.sizes.order[rowNode] = t
	before, after := w.addedBoxes(rowNode, row)
	t.loose = before.present || before.unsure || after.present || after.unsure
	next := 0 // the column after the last box
	for ch := rowNode.FirstChild; ch != nil && !w.m.spent; ch = ch.NextSibling {
		switch ch.Type {
		case html.TextNode:
			t.loose = t.loose || strings.Trim(ch.Data, cssSpaces) != ""
		case html.ElementNode:
			if !w.m.read(ch) || !w.m.pay(1) || w.gone[ch] {
				continue
			}
			in, own, hide := w.style(ch, row, nil)
			if in.own[pDisplay] == "none" || in.outOfFlow() {
				t.moved = t.moved || len(own) > 0
				continue
			}
			at, span, auto, ok := placeOf(&in, count)
			if auto && (next+span > count) {
				at = 0
			} else if auto {
				at = next
			}
			next = at + span
			t.places[ch] = at
			order := in.own[pOrder]
			t.moved = t.moved || !ok || len(own) > 0 || hide || in.own[pGridRow] != "" || order != "" && order != "0" ||
				in.own[pDisplay] == "contents" || ch.Data == "dialog"
		}
	}
	t.moved = t.moved || w.m.spent
	return t
}
