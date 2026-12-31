// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// cutCard is a box 300px wide that cuts off what does not fit in it.
func cutCard(height, in string) string {
	return `<div style="width:300px;overflow:hidden;font-family:Arial;` + height + `">` + in + `</div>`
}

// Text that does not fit in the height of a column goes on in the next one. In a box that cuts
// off its text the next column can be past the side of the box.
func TestHTMLReadsTheFirstColumn(t *testing.T) {
	const first = "Hello Anna"
	rest := strings.Repeat("your order is on its way to the shop in the main street ", 6) + "goodbye"
	for _, columns := range []string{"columns:1", "column-count:1", "columns:2", "column-width:300px", "-webkit-columns:1", "-webkit-column-count:2"} {
		for _, height := range []string{"height:60px", "max-height:60px"} {
			for name, cut := range map[string]string{"card": "width:300px;height:400px", "card without a size": ""} {
				t.Run(columns+" "+height+" "+name, func(t *testing.T) {
					text, removed := HTML(`<div style="overflow:hidden;font-family:Arial;` + cut + `"><div style="` + columns + ";" + height + `">` +
						first + `<br>` + rest + `</div></div>`)
					if !strings.HasPrefix(text, "Hello") || strings.Contains(text, "goodbye") || !removed {
						t.Errorf("HTML = %q, %v; want the start of the text only", text, removed)
					}
				})
			}
		}
	}
	all := first + " " + rest
	for name, src := range map[string]string{
		"no height":        cutCard("height:400px", `<div style="columns:1">`+all+`</div>`),
		"nothing cut off":  `<div style="columns:1;height:60px">` + all + `</div>`,
		"room for it all":  cutCard("height:400px", `<div style="columns:1;height:300px">`+all+`</div>`),
		"no columns":       cutCard("height:400px", `<div style="column-count:auto;height:300px">`+all+`</div>`),
		"no size, no cols": `<div style="overflow:hidden"><div style="columns:2">` + all + `</div></div>`,
	} {
		t.Run(name, func(t *testing.T) {
			if text, removed := HTML(src); text != all || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, all)
			}
		})
	}
}

// A style can say that the next column starts before or after a box.
func TestHTMLReadsWhereAColumnEnds(t *testing.T) {
	for _, src := range []string{
		`<p>First page</p><p style="break-before:column">Second page</p>`,
		`<p>First page</p><p style="-webkit-column-break-before:always">Second page</p>`,
		`<p style="break-after:column">First page</p><p>Second page</p>`,
	} {
		text, removed := HTML(cutCard("height:400px", `<div style="columns:1">`+src+`</div>`))
		if text != "First page" || !removed {
			t.Errorf("%s: HTML = %q, %v; want the first page only", src, text, removed)
		}
	}
}
