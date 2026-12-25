// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"testing"

	"golang.org/x/net/html"
)

func TestAttrOfFindsAnAttributeAmongFewAndMany(t *testing.T) {
	for _, src := range []string{
		`<p title="a" class="b" title="c">`,
		`<p ` + numbered(20, "data-n%d ") + `title="a" class="b" ` + numbered(20, "x%d ") + `title="c">`,
	} {
		docs, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		sortAttrs(docs[0])
		var p *html.Node
		for n := range docs[0].Descendants() {
			if n.Data == "p" {
				p = n
			}
		}
		for name, want := range map[string]string{"title": "a", "class": "b"} {
			if v, ok := attrOf(p, name); !ok || v != want {
				t.Errorf("%d attributes: %s = %q, %v; want %q", len(p.Attr), name, v, ok, want)
			}
		}
		for _, name := range []string{"a", "id", "titl", "titles", "zoom"} {
			if v, ok := attrOf(p, name); ok || v != "" {
				t.Errorf("%d attributes: %s = %q, %v; want none", len(p.Attr), name, v, ok)
			}
		}
	}
}

// Every cell gets the attributes of the table it is in, and not those of a table around that.
func TestCellsReadTheAttributesOfTheirTable(t *testing.T) {
	docs, err := Parse(`<table cellpadding="8" cellspacing="50%" border="3"><tr><td>` +
		`<table cellspacing="x" rules="all"><tr><td id="in">a</td></tr></table></td><td id="out">b</td></tr></table><p id="none">c</p>`)
	if err != nil {
		t.Fatal(err)
	}
	got, w := map[string]*tableHints{}, &walker{tables: map[*html.Node]*tableHints{}}
	for n := range docs[0].Descendants() {
		if id, ok := attrOf(n, "id"); ok {
			got[id] = w.table(n)
			if w.table(n) != got[id] {
				t.Errorf("%s: read again", id)
			}
		}
	}
	if got["none"] != nil || len(w.tables) != 2 {
		t.Errorf("no table has %+v, and there are %d", got["none"], len(w.tables))
	}
	if h := *got["out"]; h != (tableHints{"3px", "solid", sizeHint{true, 0, true}, sizeHint{true, 8, false}, sizeHint{true, 3, false}}) {
		t.Errorf("outer table: %+v", h)
	}
	if h := *got["in"]; h.line != "3px" || h.lineStyle != mayDraw || !h.spacing.set || !h.spacing.unknown || h.padding.set || h.padding.or(1) != 1 {
		t.Errorf("inner table: %+v", h)
	}
}
