// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// turned is a message with a line of text in the style given.
func turned(style string) string { return `<p style="` + style + `">MARKER</p>` }

// A box that turns around a point far outside it goes along a wide circle, and ends up off the
// page.
func TestHTMLLeavesOutTextThatATurnTakesAway(t *testing.T) {
	const spin = "animation:show 2s linear infinite"
	checkBoxes(t, false, []boxCase{
		{"half a turn", turned("transform-origin:-4000px 0;transform:rotate(180deg)")},
		{"in the property rotate", turned("transform-origin:-4000px 0;rotate:180deg")},
		{"before a value that is not one", turned("transform-origin:-4000px 0;rotate:180deg;rotate:0deg 5deg")},
		{"before two numbers and an angle", turned("transform-origin:-4000px 0;rotate:180deg;rotate:1 2 0deg")},
		{"before two axes and an angle", turned("transform-origin:-4000px 0;rotate:180deg;rotate:x y 0deg")},
		{"around an axis given with math", turned("transform-origin:-4000px 0;rotate:0 0 calc(1) 180deg")},
		{"part of a turn", turned("transform-origin:0 -4000px;transform:rotate(60deg)")},
		{"in radians", turned("transform-origin:-4000px 0;transform:rotate(3rad)")},
		{"as a matrix", turned("transform-origin:-4000px 0;transform:matrix(-1,0,0,-1,0,0)")},
		{"with a prefix", turned("-webkit-transform-origin:-4000px 0;-webkit-transform:rotate(180deg)")},
		{"around a point in em", turned("transform-origin:-250em 0;transform:rotate(180deg)")},
		{"around a point in percent", turned("transform-origin:-900% 0;transform:rotate(180deg)")},
		{"around a point below", turned("transform-origin:50% 5000px;transform:rotate(180deg)")},
		{"around a point given with one value", turned("transform-origin:-4000px;transform:rotate(180deg)")},
		{"around a point given with three values", turned("transform-origin:-4000px 0 0;transform:rotate(180deg)")},
		{"around a point that is not known", turned("transform-origin:var(--point) 0;transform:rotate(180deg)")},
		{"by an angle that is not known", turned("transform-origin:-4000px 0;rotate:var(--by)")},
		{"the point from the element around it", `<div style="transform-origin:-4000px 0"><p style="transform-origin:inherit;transform:rotate(180deg)">MARKER</p></div>`},
		{"the element around it", `<div style="transform-origin:-4000px 0;transform:rotate(180deg)"><p>MARKER</p></div>`},
		{"in the last step", moving("to{transform:rotate(180deg)}", "transform-origin:-4000px 0;animation:show 1s forwards")},
		{"the property rotate in the last step", moving("to{rotate:180deg}", "transform-origin:-4000px 0;animation:show 1s forwards")},
		{"the property rotate before a value that is not one, in the last step", moving("to{rotate:y 90deg;rotate:0deg 5deg}", "animation:show 1s forwards")},
		{"the point in the last step", moving("to{transform-origin:-4000px 0}", "transform:rotate(180deg);animation:show 1s forwards")},
		{"both in the last step", moving("to{transform-origin:-4000px 0;transform:rotate(180deg)}", "animation:show 1s forwards")},
		{"a full turn between two steps", moving("from{transform:rotate(0deg)}to{transform:rotate(360deg)}", "transform-origin:-4000px 0;"+spin)},
		{"a full turn of the property rotate", moving("to{rotate:360deg}", "transform-origin:-4000px 0;"+spin)},
		{"a full turn with the point in one step", moving("from{transform-origin:-4000px 0}to{transform:rotate(360deg)}", spin)},
	})
}

// These are kept without this too. They stand here so that they stay.
func TestHTMLKeepsTextThatATurnLeavesInItsPlace(t *testing.T) {
	const spin = "animation:show 2s linear infinite"
	var cases []boxCase
	for _, at := range []string{"50% 50%", "center", "0 0", "100% 0", "0% 100%", "top center", "left", "bottom right", "10px 10px", "1em 50%", "300px 20px", "calc(50% + 10px) 50%"} {
		for _, turn := range []string{"transform:rotate(180deg)", "transform:rotate(-8deg)", "rotate:45deg", "transform:scale(1.1) rotate(5deg)", "transform:skewX(-10deg)"} {
			cases = append(cases, boxCase{at + " " + turn, turned("transform-origin:" + at + ";" + turn)})
		}
		cases = append(cases, boxCase{at + " turning", moving("to{transform:rotate(360deg)}", "transform-origin:"+at+";"+spin)})
	}
	const far = "transform-origin:-4000px 0"
	cases = append(cases, []boxCase{
		{"a far point and no turn", turned(far)},
		{"a far point and a turn of 0", turned(far + ";transform:rotate(0deg)")},
		{"a far point and a full turn that stands still", turned(far + ";transform:rotate(360deg)")},
		{"a far point and a turn of 0 after another turn", turned(far + ";rotate:180deg;rotate:z 0deg")},
		{"a far point and a turn of 0 around an axis of three numbers", turned(far + ";rotate:180deg;rotate:0 0 1 0deg")},
		{"a far point and a small move", turned(far + ";transform:translate(10px,5px)")},
		{"a far point and a text that fades in", moving("from{opacity:.2}to{opacity:1}", far+";"+spin)},
		{"a far point that is not taken over", `<div style="` + far + `">` + turned("transform:rotate(180deg)") + `</div>`},
		{"a point that is not valid", turned(far + " 0 0;transform:rotate(180deg)")},
		{"a small swing", moving("0%,100%{transform:rotate(-4deg)}50%{transform:rotate(4deg)}", "transform-origin:top center;"+spin)},
		{"a menu that folds out", moving("from{transform:rotateX(-80deg)}to{transform:rotateX(0deg)}", "transform-origin:top center;animation:show 1s")},
		{"a text with three rules that may not apply", `<style>@supports (gap:1px){.note{rotate:3deg}}@supports (top:1cap){.note{color:#333}}@supports (width:1lh){.note{margin:9px}}</style><p class="note" style="transform-origin:0 0">MARKER</p>`},
		{"arrows beside a link", `<style>.a::after{content:"";display:inline-block;width:8px;height:8px;border:solid #222;border-width:2px 2px 0 0;transform:rotate(45deg)}.b::before{content:"";display:inline-block;border:solid #222;transform:rotate(-45deg);transform-origin:0 0}</style><p><a class="a">MARKER</a> <a class="b">more</a></p>`},
	}...)
	checkBoxes(t, true, cases)
	for _, c := range cases {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}
