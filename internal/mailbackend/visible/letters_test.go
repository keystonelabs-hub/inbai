// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// wideFace is a font that comes with the message, with letters four times as large.
const wideFace = `<style>@font-face{font-family:Brand;src:local("Verdana");size-adjust:400%}</style>`

// How large ch, ex and lh are goes by the font, and a font that comes with the message can have them of any size.
func TestHTMLReadsSizesThatGoByTheFont(t *testing.T) {
	checkPlaces(t, []placeRow{
		{"an indent in ch", `<div style="font:16px Arial;text-indent:60ch">` + cutting("width:300px;white-space:nowrap", `one`) + `</div>`, false},
		{"a small indent in ch", `<div style="font:16px Arial;text-indent:3ch">` + cutting("width:300px;white-space:nowrap", `one`) + `</div>`, true},
		{"ex less lh", cutting("width:300px;height:60px;font-family:Zapfino", `<div style="padding-top:calc(3.55lh - 14.2ex + 4px)">one</div>`), false},
		{"ch that go out against ch", cutting("width:300px;height:60px", `<div style="margin-left:calc(200px + 40ch - 40ch)">one</div>`), true},
		{"ch in a font of the message", wideFace + cutting("width:300px", `<p style="font-family:Brand;margin:0 0 0 12ch;font-size:10px">one</p>`), false},
		{"px in a font of the message", wideFace + cutting("width:300px;height:100px", `<p style="margin:0 0 0 12px">one</p>`), true},
		{"an indent that ch of a font of the message give", wideFace + `<div style="font-family:Brand;text-indent:9ch">` + cutting("width:300px;white-space:nowrap", `one`) + `</div>`, false},
		{"rlh of a font of the message", wideFace + `<style>html{font-family:Brand;line-height:3ex}</style>` + cutting("width:300px;height:60px", `<p style="margin:0;margin-top:1rlh">one</p>`), false},
		{"lines in a font of the message", wideFace + cutting("width:300px;height:60px", `<div style="font-family:Brand;line-height:normal"><br></div><p style="margin:0">one</p>`), false},
		{"a line height that is set", cutting("width:300px;height:60px", `<p style="margin:0;padding-top:1.5lh">one</p>`), true},
		{"a high line height that is set", cutting("width:300px;height:60px", `<p style="margin:0;padding-top:4lh">one</p>`), false},
	})
}
