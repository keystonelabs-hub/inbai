// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// Nobody can scroll to what stands above a page or before its left side.
func TestHTMLLeavesOutTextOutsideThePage(t *testing.T) {
	const after = `<p style="margin:0">See you there</p>`
	for _, tt := range []struct{ name, box, inner string }{
		{"before the left side", `position:absolute;left:-60px`, ""},
		{"above the top", `position:absolute;top:-40px`, ""},
		{"above the window", `position:fixed;top:-40px`, ""},
		{"before the window", `position:fixed;left:-60px`, ""},
		{"by its margin at the side", `position:absolute;left:0;margin-left:-60px`, ""},
		{"by its margin above", `position:absolute;top:0;margin-top:-40px`, ""},
		{"by a transform", `position:absolute;left:0;top:0;transform:translateX(-60px)`, ""},
		{"by its bottom", `position:absolute;bottom:100vh`, ""},
		{"with a width of its own", `position:absolute;left:-60px;width:50px`, ""},
		{"in a box that cuts off its text", `position:absolute;left:-60px;width:50px;overflow:hidden`, ""},
		{"at a size of its own", `position:absolute;left:-60px;zoom:2`, ""},
		{"by the text in it", `position:absolute;left:0;top:0`, `margin-left:-60px`},
		{"by the indent of the text in it", `position:absolute;left:0;top:0`, `text-indent:-60px`},
		{"by the box in it", `position:absolute;left:0;top:0`, `position:relative;top:-40px`},
		{"by the cut box in it", `position:absolute;left:0;top:0`, `margin-top:-40px;overflow:hidden`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, doctype := range []string{"", "<!DOCTYPE html>"} {
				src := doctype + `<div style="font:16px/20px Arial;` + tt.box + `"><div style="` + tt.inner + `">Lunch</div></div>` + after
				if got, removed := HTML(src); got != "See you there" || !removed {
					t.Errorf("HTML(%s) = %q, %v, want %q, true", src, got, removed, "See you there")
				}
			}
		})
	}
}

// A box that cuts off its text does not cut off what stands on the page, but the page still does.
func TestHTMLPlacesTextInACutBoxOnThePage(t *testing.T) {
	const box = `<div style="margin-left:100px;overflow:hidden;width:300px;font:16px/20px Arial"><p>See you there</p>`
	for _, tt := range []struct {
		name, src, want string
		removed         bool
	}{
		{"on it", box + `<div style="position:absolute;top:0;left:0">Lunch</div></div>`, "See you there\n\nLunch", false},
		{"before the left side", box + `<div style="position:absolute;top:0;left:0;margin-left:-60px">Lunch</div></div>`, "See you there", true},
		{"above the top", box + `<div style="position:absolute;top:0;margin-top:-40px">Lunch</div></div>`, "See you there", true},
		{"moved before the left side", box + `<div style="position:absolute;top:0;left:0;transform:translateX(-60px)">Lunch</div></div>`, "See you there", true},
		{"moved back to it", box + `<div style="position:absolute;top:0;left:0;margin-left:-60px;transform:translateX(80px)">Lunch</div></div>`, "See you there\n\nLunch", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, doctype := range []string{"", "<!DOCTYPE html>"} {
				if got, removed := HTML(doctype + tt.src); got != tt.want || removed != tt.removed {
					t.Errorf("HTML(%s) = %q, %v, want %q, %v", doctype+tt.src, got, removed, tt.want, tt.removed)
				}
			}
		})
	}
}

// Where the page counts, a box in it that cuts off its text still ends where it did.
func TestHTMLReadsACutBoxOnThePageAsBefore(t *testing.T) {
	for _, tt := range []struct {
		name, inner, want string
		removed           bool
	}{
		{"with only a placed box in it", `<div style="overflow:hidden;position:relative"><div style="position:absolute"><div style="overflow:hidden;width:180px">Lunch</div></div></div>See you there`, "See you there", true},
		{"with only a floated box in it", `<div style="overflow:clip"><div style="float:left"><div style="clip-path:inset(0)">Lunch</div></div></div>See you there`, "See you there", true},
		{"with only a placed box with columns in it", `<div style="overflow:hidden;position:relative"><div style="position:absolute"><div style="columns:2">Lunch</div></div></div>See you there`, "See you there", true},
		{"with a placed box and a height", `<div style="overflow:hidden;position:relative;height:40px"><div style="position:absolute"><div style="overflow:hidden;width:180px">Lunch</div></div></div>See you there`, "Lunch\nSee you there", false},
		{"in a column with room", `<table style="table-layout:fixed;width:300px"><tr><td width="150">See you there</td><td><div style="overflow:hidden">Lunch</div></td></tr></table>`, "See you there\nLunch", false},
		{"with a cell that is wide enough", `<table width="300" style="table-layout:fixed"><tr><td style="overflow:hidden"><div style="width:200px;text-align:right">Lunch</div></td></tr></table>See you there`, "Lunch\nSee you there", false},
		{"in a cut shape in a row", `<div style="display:flex"><p>See you there</p><div style="clip-path:inset(0 50% 0 0)"><div style="margin-left:-300px">Lunch</div></div></div>`, "See you there", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, box := range []string{"position:absolute;top:0", "position:absolute;left:0;top:0;width:600px", "position:fixed;top:0"} {
				for _, doctype := range []string{"", "<!DOCTYPE html>"} {
					src := doctype + `<div style="` + box + `">` + tt.inner + `</div>`
					if got, removed := HTML(src); got != tt.want || removed != tt.removed {
						t.Errorf("HTML(%s) = %q, %v, want %q, %v", src, got, removed, tt.want, tt.removed)
					}
				}
			}
		})
	}
}

func TestHTMLKeepsTextOnThePage(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"at the corner", `<div style="position:absolute;left:0;top:0">Lunch</div>`, "Lunch"},
		{"a little past the corner", `<div style="font:16px/20px Arial;position:absolute;left:-10px;top:-4px">Lunch on Monday</div>`, "Lunch on Monday"},
		{"to the right of the window", `<div style="position:absolute;left:1200px">Lunch</div>`, "Lunch"},
		{"below the window", `<div style="position:absolute;top:1500px">Lunch</div>`, "Lunch"},
		{"in the middle of a box that starts before the page", `<div style="position:absolute;left:-60px;width:600px;text-align:center">Lunch</div>`, "Lunch"},
		{"at the right of a box that starts before the page", `<div style="position:absolute;left:-60px;width:200px;text-align:right;overflow:hidden">Lunch</div>`, "Lunch"},
		{"in a box from side to side", `<div dir="rtl"><div style="position:absolute;left:0;right:0;margin-left:-60px">Lunch</div></div>`, "Lunch"},
		{"in the middle of the window", `<div style="position:absolute;left:50%;top:0;width:600px;margin-left:-300px;text-align:center">Lunch</div>`, "Lunch"},
		{"moved back to the page", `<div style="position:absolute;left:-60px;transform:translateX(80px)">Lunch</div>`, "Lunch"},
		{"in the padding of a box that starts before the page", `<div style="position:absolute;left:-60px;padding-left:80px">Lunch</div>`, "Lunch"},
		{"in a cut box beside a picture", `<div style="position:absolute;top:73px;width:40vw"><div style="float:left;width:120px">Photo</div><div style="overflow:hidden">Lunch on Monday</div></div>`, "Photo\nLunch on Monday"},
		{"in cards that cut off their text", `<div style="position:absolute;left:0;top:0;width:100%"><div style="overflow:hidden"><table width="480" align="center" style="table-layout:fixed"><tr><td><p>Lunch</p><div style="overflow:hidden;padding:0 20px">Monday</div></td></tr></table></div></div>`, "Lunch\n\nMonday"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, doctype := range []string{"", "<!DOCTYPE html>"} {
				if got, removed := HTML(doctype + tt.src); got != tt.want || removed {
					t.Errorf("HTML(%s) = %q, %v, want %q, false", doctype+tt.src, got, removed, tt.want)
				}
			}
		})
	}
}
