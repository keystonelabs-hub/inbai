// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// In each message, the signs of a list push "Lunch" out of a box that cuts off its text.
func TestHTMLNotesTextThatTheSignsOfAListPushOut(t *testing.T) {
	for _, tt := range []struct{ name, src string }{
		{"large signs", `<style>li::marker{font-size:60px}</style>` + cutBox + `width:420px;height:100px"><ul><li>See</li><li>you</li><li>Lunch</li></ul></div>`},
		{"signs that are left out", `<style>ul{list-style-position:inside;margin:0;padding:0;text-indent:-42px}li::marker{content:""}</style>` + cutBox + `width:420px"><ul><li>Lunch</li></ul></div>`},
		{"signs with high lines", `<style>li::marker{line-height:60px;font:30px/60px Arial}</style>` + cutBox + `width:420px;height:100px"><ul style="margin:0"><li>See</li><li>you</li><li>Lunch</li></ul></div>`},
		{"long signs", `<style>li{list-style-position:inside}li::marker{content:"MMMMMMMMMMMMMMMMMMMMMMMM"}</style>` + cutBox + `width:300px;white-space:nowrap"><ul><li>Lunch</li></ul></div>`},
		{"an older box as a sign", `<style>p{margin:0}p::before{content:"1";display:-webkit-box;width:20px;height:20px}</style>` + cutBox + `width:420px;height:80px"><p>See</p><p>you</p><p>Lunch</p></div>`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, removed := HTML(tt.src); !removed {
				t.Errorf("got %q, without the note", got)
			}
		})
	}
}

func TestHTMLKeepsTextBesideTheSignsOfAList(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"small signs", `<style>li::marker{font-size:12px;color:red}</style>` + cutBox + `width:420px;height:100px"><ul style="margin:0"><li>See</li><li>Lunch</li></ul></div>`, "- See\n- Lunch"},
		{"check marks", `<style>ul{margin:0;list-style:none}li::before{content:"\2713";margin-right:8px;color:green}</style>` + cutBox + `width:420px;height:60px"><ul><li>See</li><li>Lunch</li></ul></div>`, "- See\n- Lunch"},
		{"signs from a property", `<style>ul{margin:0;--sign:square}li{list-style-type:var(--sign)}</style>` + cutBox + `width:420px;height:60px"><ul><li>See</li><li>Lunch</li></ul></div>`, "- See\n- Lunch"},
		{"no signs", `<style>ul{margin:0}li::marker{content:""}</style>` + cutBox + `width:420px;height:60px"><ul><li>See</li><li>Lunch</li></ul></div>`, "- See\n- Lunch"},
		{"bold signs of two letters", `<style>ol{margin:0}li::marker{font-weight:bold;content:"1. "}</style>` + cutBox + `width:420px;height:60px"><ol><li>See</li><li>Lunch</li></ol></div>`, "- See\n- Lunch"},
		{"signs of more than one number", `<style>ol{margin:0}li::marker{content:counters(list-item,".") " "}</style>` + cutBox + `width:420px;height:60px"><ol><li>See</li><li>Lunch</li></ol></div>`, "- See\n- Lunch"},
		{"signs of letters", `<style>ol{margin:0;list-style-position:inside}li::marker{content:counter(list-item,lower-alpha) ") "}</style>` + cutBox + `width:420px;height:60px"><ol><li>See</li><li>Lunch</li></ol></div>`, "- See\n- Lunch"},
		{"a word as the sign", `<style>li{list-style-position:inside}li::marker{content:"Step: "}</style>` + cutBox + `width:300px;white-space:nowrap"><ul><li>See</li><li>Lunch</li></ul></div>`, "- See\n- Lunch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, removed := HTML(tt.src)
			if removed || got != tt.want {
				t.Errorf("got %q, removed %v, want %q", got, removed, tt.want)
			}
		})
	}
}
