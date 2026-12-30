// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// note is a message with a line of text in the class note, after the style rules given. inline
// is its style attribute.
func note(rules, inline string) string {
	return `<style>` + rules + `</style><p id="line" class="note" style="` + inline + `">MARKER</p>`
}

// Some mail apps read -webkit-opacity as another name of opacity, and others read opacity only.
// The text is left out when a person with either of them does not see it.
func TestHTMLLeavesOutTextThatAnOlderNameOfOpacityHides(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"the older name", note(".note{-webkit-opacity:0}", "")},
		{"in the style attribute", note("", "-webkit-opacity:0")},
		{"a value near zero", note("", "-webkit-opacity:5%")},
		{"the plain name then it", note("", "opacity:1;-webkit-opacity:0")},
		{"the plain name hides, then it shows", note("", "opacity:0;-webkit-opacity:1")},
		{"it shows, then the plain name hides", note("", "-webkit-opacity:1;opacity:0")},
		{"important on it", note("", "-webkit-opacity:0!important;opacity:1")},
		{"important on it, and the other one shows", note("", "opacity:0;-webkit-opacity:1!important")},
		{"important on the plain name", note("", "opacity:0!important;-webkit-opacity:1")},
		{"a more specific rule with it", note("#line{-webkit-opacity:0}.note{opacity:1}", "")},
		{"a more specific rule with the plain name", note("#line{-webkit-opacity:1}.note{opacity:0}", "")},
		{"the style attribute against a rule", note(".note{opacity:1}", "-webkit-opacity:0")},
		{"a rule that the style attribute does not take back", note(".note{opacity:0}", "-webkit-opacity:1")},
		{"a variable", note("", "-webkit-opacity:var(--seen)")},
		{"in a step", moving("to{-webkit-opacity:0}", "animation:show 1s forwards")},
		{"in a step, with the plain name shown", moving("to{opacity:1;-webkit-opacity:0}", "animation:show 1s forwards")},
		{"with a prefixed animation", `<style>@-webkit-keyframes show{to{-webkit-opacity:0}}.note{-webkit-animation:show 1s forwards}</style><p class="note">MARKER</p>`},
	})
}

func TestHTMLKeepsTextThatAnOlderNameOfOpacityShows(t *testing.T) {
	checkBoxes(t, true, []boxCase{
		{"shown", note("", "-webkit-opacity:1")},
		{"overridden by the plain name after it", note("", "-webkit-opacity:0;opacity:1")},
		{"nearly shown", note(".note{-webkit-opacity:.9}", "")},
		{"not a value", note("", "-webkit-opacity:none")},
		{"the plain name twice", note("", "opacity:0;opacity:1")},
		{"the older name overridden", note("", "-webkit-opacity:0;-webkit-opacity:1")},
		{"overridden by the word that resets it", note("", "-webkit-opacity:0;-webkit-opacity:initial")},
		{"overridden by an important value", note("", "-webkit-opacity:1!important;-webkit-opacity:0")},
		{"overridden by a more specific rule", note("#line{-webkit-opacity:1}.note{-webkit-opacity:0}", "")},
		{"overridden by the style attribute", note(".note{-webkit-opacity:0}", "-webkit-opacity:1")},
		{"one view low on one element and the other on the next", `<div style="-webkit-opacity:.2"><p style="-webkit-opacity:1;opacity:1">MARKER</p></div>`},
		{"each view faded on a different element", `<div style="opacity:.2;-webkit-opacity:1"><p style="opacity:1;-webkit-opacity:.2">MARKER</p></div>`},
		{"a step that shows", moving("from{-webkit-opacity:0}to{-webkit-opacity:1}", "animation:show 1s forwards")},
	})
}

// Each of the two mail apps sees its own share of the background under the element.
func TestHTMLReadsTheColoursUnderAnOlderNameOfOpacity(t *testing.T) {
	const pale, dark = "color:#c00;background:#111;", "color:#333;background:#fff;"
	checkBoxes(t, false, []boxCase{
		{"pale with the older name only", note("", pale+"-webkit-opacity:.4")},
		{"pale with the plain name only", note("", pale+"opacity:.4;-webkit-opacity:1")},
		{"pale in the box around it", `<div style="` + pale + `-webkit-opacity:.4"><p>MARKER</p></div>`},
		{"pale in a step", moving("50%{-webkit-opacity:.4}", pale+"animation:show 2s infinite")},
		{"pale with a rule that may not apply", note(".note{"+pale+"}@supports (display:grid){.note{-webkit-opacity:.4}}", "")},
	})
	checkBoxes(t, true, []boxCase{
		{"dark with the older name only", note("", dark+"-webkit-opacity:.4")},
		{"dark with both names", note("", dark+"opacity:.6;-webkit-opacity:.4")},
		{"dark in a step", moving("50%{-webkit-opacity:.5}", dark+"animation:show 2s infinite")},
	})
}

// A box with an offset path is drawn at a place along that path, which is not worked out here.
func TestHTMLLeavesOutTextOnAnOffsetPath(t *testing.T) {
	const path = `path('M 0 0 L 40 0')`
	const short = "offset:" + path
	const long = "offset-path:" + path
	checkBoxes(t, false, []boxCase{
		{"the short form", note("", short)},
		{"the long form", note("", long)},
		{"in a rule", note(".note{"+long+"}", "")},
		{"a ray", note("", "offset-path:ray(45deg)")},
		{"a circle", note("", "offset-path:circle(50%)")},
		{"a drawing that is named", note("", "offset-path:url(#line)")},
		{"the edge of the box around", note("", "offset-path:border-box")},
		{"a position and a path", note("", "offset:10px 20px "+path+" 30px")},
		{"a variable", note("", "offset-path:var(--way)")},
		{"a variable in the short form", note("", "offset:var(--way)")},
		{"then a value that is not valid", note("", long+";offset-path:auto")},
		{"important, then none", note("", long+"!important;offset-path:none")},
		{"important in a rule", note(".note{"+long+"!important}", "offset:none")},
		{"a more specific rule", note("#line{"+long+"}.note{offset-path:none}", "")},
		{"the style attribute against a rule", note(".note{offset-path:none}", short)},
		{"from the box around", `<div style="` + long + `"><p>MARKER</p></div>`},
		{"taken from the box around", `<div style="` + long + `"><p style="offset-path:inherit">MARKER</p></div>`},
		{"in a step", moving("to{"+long+"}", "animation:show 1s forwards")},
		{"the short form in a step", moving("to{"+short+"}", "animation:show 1s forwards")},
		{"a step along the path of the element", moving("to{offset-distance:100%}", long+";animation:show 1s forwards")},
	})
}

func TestHTMLKeepsTextWithoutAnOffsetPath(t *testing.T) {
	const long = "offset-path:path('M 0 0 L 40 0')"
	cases := []boxCase{
		{"a distance alone", note("", "offset-distance:100%")},
		{"the other parts alone", note("", "offset-rotate:90deg;offset-anchor:top;offset-position:left")},
		{"then none", note("", long+";offset-path:none")},
		{"then the short form with none", note("", long+";offset:none")},
		{"the short form, then the long form with none", note("", "offset:path('M 0 0 L 40 0');offset-path:none")},
		{"none that is important", note("", "offset-path:none!important;"+long)},
		{"none in the style attribute", note(".note{"+long+"}", "offset-path:none")},
		{"a value that is not valid", note("", "offset-path:auto")},
		{"another value that is not valid", note("", "offset-path:normal")},
		{"in a step", moving("to{offset-path:none}", "animation:show 1s forwards")},
	}
	for _, v := range []string{"none", "initial", "unset", "revert", "revert-layer", "inherit"} {
		cases = append(cases, boxCase{v, note("", "offset-path:"+v)}, boxCase{"short " + v, note("", "offset:"+v)})
	}
	for _, v := range []string{"auto", "normal"} {
		cases = append(cases, boxCase{"short " + v, note("", "offset:"+v)})
	}
	checkBoxes(t, true, cases)
}
