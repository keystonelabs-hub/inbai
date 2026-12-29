// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"
	"testing"
)

func TestParseKeyframesSortingAndExpansion(t *testing.T) {
	stops := parseKeyframes(`
		to { opacity: 0 }
		75%, 25% { opacity: 0.5 }
		50% { opacity: 0.2 }
		50% { opacity: 0.9 }
		from { opacity: 1 }
		-10% { opacity: 0 }
		120% { opacity: 0 }
		middle { opacity: 0 }
	`)
	wantPcts := []float64{0, 25, 50, 50, 75, 100}
	if len(stops) != len(wantPcts) {
		t.Fatalf("got %d stops (%v), want %d", len(stops), stops, len(wantPcts))
	}
	for i, w := range wantPcts {
		if stops[i].pct != w {
			t.Errorf("stop %d: pct=%v, want %v", i, stops[i].pct, w)
		}
	}
	// Ties must remain in source order so later declarations win.
	if stops[2].decls[0].v != "0.2" || stops[3].decls[0].v != "0.9" {
		t.Errorf("tie order broken: got %v then %v, want 0.2 then 0.9", stops[2].decls[0].v, stops[3].decls[0].v)
	}
	if stops[0].decls[0].v != "1" || stops[5].decls[0].v != "0" {
		t.Errorf("from/to values wrong: from=%v to=%v, want 1 and 0", stops[0].decls[0].v, stops[5].decls[0].v)
	}
}

func TestSheetStoresParsedKeyframes(t *testing.T) {
	sh := newSheet()
	sh.parse(stripComments(`
		@keyframes fade { to { opacity: 0 } from { opacity: 1 } }
		@-webkit-keyframes slide { 100%, 0% { opacity: 1 } }
		@-moz-keyframes pulse { 50% { opacity: 0.5 } }
	`), always, 0)
	if got := sh.keyframes["fade"]; len(got) != 2 || got[0].pct != 0 || got[1].pct != 100 {
		t.Errorf("fade keyframes = %v, want sorted [0, 100]", got)
	}
	if got := sh.keyframes["slide"]; len(got) != 2 || got[0].pct != 0 || got[1].pct != 100 {
		t.Errorf("slide keyframes = %v, want expanded sorted [0, 100]", got)
	}
	if got := sh.keyframes["pulse"]; len(got) != 1 || got[0].pct != 50 {
		t.Errorf("pulse keyframes = %v, want [50]", got)
	}
}

func TestVendorPrefixedTransformOrigin(t *testing.T) {
	// Parse declarations for all supported transform-origin names.
	for _, c := range []struct {
		src  string
		want []prop
	}{
		{"transform-origin: left top", []prop{pOriginX, pOriginY}},
		{"-webkit-transform-origin: 20px 30px", []prop{pOriginXAlt, pOriginYAlt, pOdd}},
		{"-moz-transform-origin: top right", []prop{pOriginXAlt, pOriginYAlt, pOdd}},
		{"-webkit-transform-origin-x: -9999px", []prop{pOriginXAlt, pOdd}},
		{"-webkit-transform-origin-y: 10px", []prop{pOriginYAlt, pOdd}},
	} {
		decls := parseDecls(c.src, nil)
		var got []prop
		for _, d := range decls {
			got = append(got, d.p)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: props=%v, want %v", c.src, got, c.want)
		}
	}

	// Prefixed origin shifting a scaled box off-screen or out of a clipping box hides text.
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"moz origin off-screen", `<div style="transform:scale(1.5);-moz-transform-origin:-9999px 0">details</div><p>Summary</p>`, "Summary", true},
		{"webkit origin overrides safe standard origin", `<div style="transform:scale(1.5);transform-origin:0 0;-webkit-transform-origin:-9999px 0">details</div><p>Summary</p>`, "Summary", true},
		{"webkit origin-x off-screen", `<div style="transform:scale(1.5);-webkit-transform-origin-x:-9999px">details</div><p>Summary</p>`, "Summary", true},
		{"webkit origin-y off-screen", `<div style="transform:scale(1.5);-webkit-transform-origin-y:-9999px">details</div><p>Summary</p>`, "Summary", true},
		{"moz origin clipped out of box", `<div style="overflow:hidden;width:100px;height:60px;line-height:20px"><div style="transform:scale(1.5);-moz-transform-origin:-400px 0">details</div></div><p>Summary</p>`, "Summary", true},
		{"pure translate ignores prefixed origin", `<div style="transform:translateX(10px);-webkit-transform-origin:-9999px 0">Summary</div>`, "Summary", false},
		{"small scale with safe origin stays visible", `<div style="transform:scale(1.1);transform-origin:0 0">Summary</div>`, "Summary", false},
	} {
		text, removed := HTML(row.src)
		if text = strings.Join(strings.Fields(text), " "); text != row.want || removed != row.removed {
			t.Errorf("%s: got (%q, removed=%v), want (%q, removed=%v)", row.name, text, removed, row.want, row.removed)
		}
	}
}
