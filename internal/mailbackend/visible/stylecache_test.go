// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"
	"testing"
)

// TestStyleCacheMatchesUncached verifies that keeping resolved styles across readings
// produces the same text, hiddenTextRemoved flag, and step count as reading without the cache.
func TestStyleCacheMatchesUncached(t *testing.T) {
	cases := []struct {
		name string
		srcs []string
	}{
		{
			name: "plain tables in clipping box",
			srcs: []string{`<div style="overflow:hidden;width:600px">` +
				strings.Repeat(`<table><tr><td>Hello</td><td>World</td></tr></table>`, 20) + `</div>`},
		},
		{
			name: "tables with placed box",
			srcs: []string{`<div style="position:relative;left:6px">Banner</div>` +
				`<div style="overflow:hidden;width:600px">` +
				strings.Repeat(`<table><tr><td>One</td><td>Two</td></tr></table>`, 20) + `</div>`},
		},
		{
			name: "nested tables with attributes",
			srcs: []string{`<div style="position:relative;left:4px">Top</div>` +
				`<div style="overflow:hidden;width:600px">` +
				strings.Repeat(`<table cellpadding="4" cellspacing="2" border="1"><tr><td><table><tr><td>A</td><td>B</td></tr></table></td></tr></table>`, 12) + `</div>`},
		},
		{
			name: "border-collapse tables",
			srcs: []string{`<div style="overflow:hidden;width:500px">` +
				strings.Repeat(`<table style="border-collapse:collapse;border:1px solid #000"><tr><td style="border:1px solid #000">Cell 1</td><td>Cell 2</td></tr></table>`, 10) + `</div>`},
		},
		{
			name: "inline-tables side by side",
			srcs: []string{`<div style="overflow:hidden">` +
				strings.Repeat(`<table style="display:inline-table"><tr><td>Hello</td><td>World</td></tr></table>`, 25) + `</div>`},
		},
		{
			name: "nested inline-flex with image",
			srcs: []string{`<div style="overflow:hidden">` +
				strings.Repeat(`<div style="display:inline-flex;overflow:hidden">`, 25) +
				`<img width="10" height="10">Inside` +
				strings.Repeat(`</div>`, 25) + `</div>`},
		},
		{
			name: "tables flex rows and fr grids",
			srcs: []string{`<div style="overflow:hidden">` +
				strings.Repeat(`<div style="display:grid;grid-template-columns:1fr 2fr"><table><tr><td>A</td><td>B</td></tr></table><div style="display:flex"><span>C</span><span>D</span></div></div>`, 15) + `</div>`},
		},
		{
			name: "multi-view media queries and dark scheme",
			srcs: []string{`<style>
				.note { color: #111; }
				@media (max-width: 600px) { .hide-small { display: none; } }
				@media (prefers-color-scheme: dark) { .note { color: #eee; } }
			</style>
			<meta name="color-scheme" content="light dark">
			<div style="overflow:hidden;width:600px">
				<p class="note">Visible</p>
				<p class="hide-small">Only wide</p>
				<table><tr><td>Cell A</td><td>Cell B</td></tr></table>
			</div>`},
		},
		{
			name: "custom properties and quirks",
			srcs: []string{`<style>:root { --neg: -20px; } .q { margin-left: 10; }</style>
			<div style="overflow:hidden;width:300px">
				<div class="q" style="margin-top:var(--neg)">Shifted</div>
				<div style="color:red">Plain</div>
				<div style="color:red">Plain</div>
			</div>`},
		},
		{
			name: "offset ancestors with aside and over",
			srcs: []string{`<div style="overflow:hidden;width:100px">
				<div style="position:relative;left:-200px">
					<div>First</div>
					<div>Second</div>
					<div style="position:relative;left:200px">Back in view</div>
				</div>
			</div>`},
		},
		{
			name: "multi-part message",
			srcs: []string{
				`<style>.gone{display:none}</style><p>Part one</p><p class="gone">Hidden</p>`,
				`<div style="overflow:hidden"><table><tr><td>Part two</td><td class="gone">Hidden too</td></tr></table></div>`,
			},
		},
		{
			name: "reread for height with bottom placement",
			srcs: []string{`<div style="overflow:hidden;height:60px;position:relative">
				<table><tr><td>Row 1</td><td>Val 1</td></tr></table>
				<table><tr><td>Row 2</td><td>Val 2</td></tr></table>
				<div style="position:absolute;bottom:0">Footer</div>
			</div>`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			disableStyleCache = false
			gotTexts, gotRemoved, gotWork := parts(tc.srcs)

			disableStyleCache = true
			wantTexts, wantRemoved, wantWork := parts(tc.srcs)
			disableStyleCache = false

			if !slices.Equal(gotTexts, wantTexts) {
				t.Errorf("texts differ:\n got: %q\nwant: %q", gotTexts, wantTexts)
			}
			if gotRemoved != wantRemoved {
				t.Errorf("removed = %v, want %v", gotRemoved, wantRemoved)
			}
			if gotWork != wantWork {
				t.Errorf("work = %d, want %d", gotWork, wantWork)
			}
		})
	}
}
