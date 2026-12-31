// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"strings"
	"testing"
)

// moving is a message with a line of text that has the animation run, in the style of the class
// note, and the steps given.
func moving(steps, run string) string {
	return `<style>@keyframes show{` + steps + `}.note{` + run + `}</style><p class="note">MARKER</p>`
}

const (
	fadeIn  = "from{opacity:0}to{opacity:1}"
	fadeOut = "from{opacity:1}to{opacity:0}"
)

// An element stays on the last step of an animation that says so, and an animation that is
// paused, or never ends, can stay on any step.
func TestHTMLLeavesOutTextThatAnAnimationHidesForGood(t *testing.T) {
	const card, end = `<div style="overflow:hidden;width:300px">`, `</div>`
	cases := []boxCase{
		{"stays on the last step", moving(fadeOut, "animation:show 1s forwards")},
		{"stays on the last step after a wait", moving(fadeOut, "animation:show 1s ease-out 2s 1 both")},
		{"in the style attribute", `<style>@keyframes show{to{opacity:0}}</style><p style="animation:show 1s forwards">MARKER</p>`},
		{"with one name for each part", moving(fadeOut, "animation-name:show;animation-duration:1s;animation-fill-mode:forwards")},
		{"with a prefix", `<style>@-webkit-keyframes show{` + fadeOut + `}.note{-webkit-animation:show 1s;-webkit-animation-fill-mode:both}</style><p class="note">MARKER</p>`},
		{"never ends", moving("from,to{visibility:hidden}", "animation:show 1s infinite")},
		{"paused", moving("from{color:transparent}to{color:#222}", "animation:show 1s;animation-play-state:paused")},
		{"paused by the style attribute", `<style>@keyframes show{` + fadeIn + `}.note{animation:show 1s}</style><p class="note" style="animation-play-state:paused">MARKER</p>`},
		{"takes very long", moving(fadeIn, "animation:show 3600s")},
		{"waits very long", moving(fadeIn, "animation:show 1s 3600s both")},
		{"runs back", moving(fadeIn, "animation:show 1s reverse forwards")},
		{"steps in another order", moving("to{opacity:0}50%{opacity:.5}from{opacity:1}", "animation:show 1s forwards")},
		{"first and last step in one", moving("0%,100%{opacity:0}50%{opacity:1}", "animation:show 1s forwards")},
		{"steps given twice", `<style>@keyframes show{to{opacity:1}}</style>` + moving(fadeOut, "animation:show 1s forwards")},
		{"steps inside another rule", `<style>@media screen{@keyframes show{to{opacity:0}}}.note{animation:show 1s forwards}</style><p class="note">MARKER</p>`},
		{"the name in a variable", moving(fadeOut, "--name:show;animation:var(--name) 1s forwards")},
		{"the colour behind it", moving("to{color:#eee;background:#eee}", "animation:show 1s forwards")},
		{"the colours of two animations", `<style>@keyframes back{to{background:#345}}</style>` + moving("to{color:#345}", "animation:show 1s forwards,back 1s forwards")},
		{"a filter", moving("to{filter:opacity(0)}", "animation:show 1s forwards")},
		{"turned to its side", moving("to{rotate:y 90deg}", "animation:show 1s forwards")},
		{"on the element around it", `<style>@keyframes show{to{color:#fff}}</style><div style="animation:show 1s forwards"><p>MARKER</p></div>`},
		{"on a row of a table", `<style>@keyframes show{` + fadeOut + `}</style><table><tr style="animation:show 1s forwards"><td>MARKER</td></tr></table>`},
		{"next to a reset", moving("to{opacity:0;all:initial}", "animation:show 1s forwards")},
		{"in place of the style attribute", `<style>@keyframes show{` + fadeOut + `}.note{animation:show 1s forwards}</style><p class="note" style="opacity:1">MARKER</p>`},
	}
	for _, decl := range []string{"clip-path:inset(50%)", "font-size:0", "scale:0", "display:none", "opacity:0"} {
		note := moving("to{"+decl+"}", "animation:show 1s forwards")
		cases = append(cases, boxCase{decl, note}, boxCase{decl + " in a box that cuts off its text", card + note + end})
	}
	checkBoxes(t, false, cases)
}

func TestHTMLKeepsTextThatAnAnimationShows(t *testing.T) {
	const pulse = "0%,100%{opacity:1}50%{opacity:.5}"
	cases := []boxCase{
		{"fades in", moving(fadeIn, "animation:show 1s")},
		{"fades in and stays", moving(fadeIn, "animation:show 1s ease-out .5s both")},
		{"fades in with one name for each part", moving(fadeIn, "animation-name:show;animation-duration:1s;animation-fill-mode:both")},
		{"fades in with a prefix", `<style>@-webkit-keyframes show{` + fadeIn + `}</style>` + moving(fadeIn, "-webkit-animation:show 1s both;animation:show 1s both")},
		{"fades in three times", moving(fadeIn, "animation:show 1s 3 forwards")},
		{"fades in and moves", `<style>@keyframes rise{from{transform:translateY(20px)}to{transform:none}}</style>` + moving(fadeIn, "animation:show 1s both,rise 1s both")},
		{"fades in with a bounce", moving(fadeIn, "animation:show 1s cubic-bezier(.68,-.55,.27,1.55) both")},
		{"pulses", moving(pulse, "animation:show 2s infinite")},
		{"pulses there and back", moving("from{opacity:1}to{opacity:.5}", "animation:show 2s ease-in-out infinite alternate")},
		{"grows and shrinks", moving("50%{transform:scale(1.05)}", "animation:show 2s infinite")},
		{"turns", moving("to{transform:rotate(360deg)}", "animation:show 2s linear infinite")},
		{"goes through colours", moving("0%,100%{color:#c00}33%{color:#060}66%{color:#006}", "animation:show 4s infinite")},
		{"a style that wins", moving(fadeOut, "animation:show 1s forwards;opacity:1!important")},
		{"a step cannot be important", moving("to{opacity:0!important}", "animation:show 1s forwards")},
		{"no steps", `<style>.note{animation:show 1s infinite}</style><p class="note">MARKER</p>`},
		{"steps no element asks for", `<style>@keyframes show{` + fadeOut + `}</style><p>MARKER</p>`},
		{"a colour of its own", `<style>@keyframes show{to{color:#fff}}</style><div style="animation:show 1s forwards"><p style="color:#222">MARKER</p></div>`},
		{"a visibility of its own", `<style>@keyframes show{to{visibility:hidden}}</style><div style="animation:show 1s forwards"><p style="visibility:visible">MARKER</p></div>`},
		{"a change on hover", `<style>.link{color:#06c;transition:color .3s ease,opacity .3s}.link:hover{color:#fff;opacity:0}</style><a class="link" href="https://example.com">MARKER</a>`},
	}
	checkBoxes(t, true, cases)
	for _, c := range cases {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
}

// An animation that runs once or a few times, and does not hold its last step, gives the element
// its own style back.
func TestHTMLKeepsTextThatComesBackAfterAnAnimation(t *testing.T) {
	var kept, left []boxCase
	for _, run := range []string{"show 1s", "show 1s ease-in 2s", "show 2s 3", "show 1s backwards", "show 1s alternate 2"} {
		kept = append(kept, boxCase{run, moving(fadeOut, "animation:"+run)})
	}
	for _, run := range []string{"show 1s paused", "show 1s infinite", "show 1s 500", "show 3600s", "show 1s forwards"} {
		left = append(left, boxCase{run, moving(fadeOut, "animation:"+run)})
	}
	checkBoxes(t, true, kept)
	checkBoxes(t, false, left)
}

// Between two steps an animation can stay on a style that neither of them gives. Only the text
// that is hidden there is left out.
func TestHTMLLeavesOutOnlyTheTextHiddenBetweenTwoSteps(t *testing.T) {
	const run = `<div style="background:#999;animation:show 2s infinite alternate"><p>MARKER</p><p style="color:#c00">other</p></div>`
	for _, c := range []struct {
		steps         string
		shown, others bool
	}{
		{"from{color:#000}to{color:#fff}", false, true},
		{"from{color:#000}to{color:#444}", true, true},
		{"from{background:#000}to{background:#fff}", false, false},
		{"from{background:#ccc}to{background:#fff}", true, true},
		{"from{transform:rotateY(0)}to{transform:rotateY(180deg)}", false, false},
		{"from{transform:rotateY(0)}to{transform:rotateY(20deg)}", true, true},
		{"from{scale:-1}to{scale:1}", false, false},
		{"from{scale:calc(0 - 1)}to{scale:1}", false, false},
		{"from{scale:1}to{scale:1.1}", true, true},
	} {
		got, removed := HTML(`<style>@keyframes show{` + c.steps + `}</style><p>start</p>` + run)
		if strings.Contains(got, "MARKER") != c.shown || strings.Contains(got, "other") != c.others || !strings.Contains(got, "start") {
			t.Errorf("%s: text %q", c.steps, got)
		}
		if removed == (c.shown && c.others) {
			t.Errorf("%s: removed is %v", c.steps, removed)
		}
	}

	// These go past the values of the steps.
	checkBoxes(t, false, []boxCase{
		{"an easing that goes past the end", moving("from{opacity:1}to{opacity:.9}", "animation:show 1s cubic-bezier(.5,9,.5,9) infinite")},
		{"such an easing in a step", moving("from{opacity:1;animation-timing-function:cubic-bezier(.5,9,.5,9)}to{opacity:.9}", "animation:show 1s infinite")},
		{"an easing that is a list", moving("from{opacity:1}to{opacity:.9}", "animation:show 1s linear(0,9,0) infinite")},
	})
}

// An animation never goes between a style that a rule gives which may not apply and one that the
// element has without that rule.
func TestHTMLTakesTheStepsOfAnAnimationOneCaseAtATime(t *testing.T) {
	const swap = `<style>.note{color:#111;background:#fff}@supports (display:grid){.note{color:#fff;background:#111}}</style>`
	const pulse = "50%{opacity:.8}"
	const themes = `<style>.note{color:#111;background:#fff}@supports (display:grid){.note{color:#eee;background:#333}}@supports (display:flex){.note{color:#eee;background:#036}}</style>`
	kept := []boxCase{
		{"a rule that swaps light and dark", swap + moving(pulse, "animation:show 2s infinite")},
		{"on the element around it", swap + `<style>@keyframes show{` + pulse + `}</style><div class="note"><p style="animation:show 2s infinite">MARKER</p></div>`},
		{"two animations", swap + `<style>@keyframes grow{50%{scale:1.1}}</style>` + moving(pulse, "animation:show 2s infinite,grow 2s infinite")},
		{"a step that sets the colour", swap + moving("50%{color:#999}", "animation:show 2s infinite")},
		{"a step that sets the background", swap + moving("50%{background:#777}", "animation:show 2s infinite")},
		{"two rules that each set the colours", themes + moving("to{opacity:.8}", "animation:show 1s forwards")},
		{"two such rules and a pulse", themes + moving(pulse, "animation:show 2s infinite")},
		{"two such rules and a step that sets the colour", themes + moving("50%{color:#999}", "animation:show 2s infinite")},
	}
	checkBoxes(t, true, kept)
	for _, c := range kept {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
	checkBoxes(t, false, []boxCase{
		{"hidden in a step", swap + moving("50%{opacity:0}", "animation:show 2s infinite")},
		{"hidden in a step with the rule", swap + moving("50%{color:#111}", "animation:show 2s infinite")},
		{"hidden between two steps", swap + moving("from{color:#000}to{color:#fff}", "animation:show 2s infinite")},
		{"hidden with the first of two rules", `<style>.note{color:#111;background:#fff}@supports (display:grid){.note{background:#777}}@supports (display:flex){.note{color:#c00;background:#111}}</style>` + moving("to{color:#777}", "animation:show 1s forwards")},
		{"hidden with the second of two rules", `<style>.note{color:#111;background:#fff}@supports (display:flex){.note{color:#c00;background:#111}}@supports (display:grid){.note{background:#777}}</style>` + moving("to{color:#777}", "animation:show 1s forwards")},
		{"hidden between two steps with the rule", `<style>.note{color:#c00;background:#fff}@supports (display:grid){.note{background:#777}}</style>` + moving("from{color:#000}to{color:#fff}", "animation:show 2s infinite alternate")},
	})
}

// Two colours can be as light as each other at one opacity and not at another, so a step that
// makes an element fade does not make its text count as seen.
func TestHTMLReadsTheColoursOfAStepAtEachOpacity(t *testing.T) {
	const pulse = "50%{opacity:.5}"
	checkBoxes(t, true, []boxCase{
		{"dark on light", `<style>.note{color:#c00;background:#fff}</style>` + moving(pulse, "animation:show 2s infinite")},
	})
	checkBoxes(t, false, []boxCase{
		{"as light as what is under it", `<style>.note{color:#f00;background:#7f7f7f}</style>` + moving(pulse, "animation:show 2s infinite")},
		{"with a rule that may not apply", `<style>.note{color:#f00;background:#fff}@supports (display:grid){.note{background:#7f7f7f}}</style>` + moving(pulse, "animation:show 2s infinite")},
	})
}

// An opacity makes the background of an element paler too, and not only the text on it.
func TestHTMLReadsTheColoursUnderAnOpacity(t *testing.T) {
	note := func(css, more string) string {
		return `<style>.note{` + css + `}` + more + `</style><p class="note">MARKER</p>`
	}
	const themes = `.note{background:#fff}@supports (display:grid){.note{background:#0a5}}`
	inside := func(css string) string {
		return `<style>` + themes + `@keyframes show{` + css + `}</style><div class="note"><p style="animation:show 2s infinite alternate">MARKER</p></div>`
	}
	kept := []boxCase{
		{"dark on white", note("color:#333;background:#fff;opacity:.4", "")},
		{"white on dark", note("color:#fff;background:#036;opacity:.4", "")},
		{"grey on white", note("color:#777;background:#fff;opacity:.6", "")},
		{"on a dark box", `<div style="background:#111">` + note("color:#fff;background:#036;opacity:.4", "") + `</div>`},
		{"the box around it", `<div style="background:#036;color:#fff;opacity:.5"><p>MARKER</p></div>`},
		{"dark in a step on one of two backgrounds", inside("from{color:#111}to{color:#222;opacity:.6}")},
		{"a fade that ends", `<style>@keyframes show{from{opacity:.2}}</style><p style="color:#111;background:#ddd;animation:show 1s">MARKER</p>`},
	}
	checkBoxes(t, true, kept)
	for _, c := range kept {
		if _, removed := HTML(c.src); removed {
			t.Errorf("%s: removed is true", c.name)
		}
	}
	checkBoxes(t, false, []boxCase{
		{"pale on pale", note("color:#c00;background:#111;opacity:.4", "")},
		{"pale in the box around it", `<div style="background:#111;color:#c00;opacity:.4"><p>MARKER</p></div>`},
		{"pale with a rule that may not apply", note("color:#c00;background:#111", "@supports (display:grid){.note{opacity:.4}}")},
		{"pale in a step", note("color:#c00;background:#111;animation:show 2s infinite", "@keyframes show{50%{opacity:.4}}")},
		{"grey between two backgrounds", inside("from{color:#777;background:#ffd}to{color:#777;background:#0a5;opacity:.6}")},
	})
}

// An element can have several styles at once when rules may or may not apply. One with too many
// is left out.
func TestHTMLLimitsTheStylesOfOneElement(t *testing.T) {
	rules := func(n int) string {
		var b strings.Builder
		b.WriteString(`<style>.note{color:#111;background:#fff}`)
		for i := range n {
			fmt.Fprintf(&b, "@supports (display:grid){.note{%s}}", []string{"color:#222", "background:#eee", "font-size:18px", "opacity:.9"}[i])
		}
		return b.String() + `</style><p class="note">MARKER</p>`
	}
	checkBoxes(t, true, []boxCase{{"three rules", rules(3)}})
	checkBoxes(t, false, []boxCase{{"four rules", rules(4)}})
}

// An element with more steps than are tried is left out, and so is a message that takes too much
// work. Steps that nothing asks for cost nothing.
func TestHTMLLimitsTheStepsItTries(t *testing.T) {
	steps := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "%d%%{color:#%06x}", i, i)
		}
		return b.String()
	}
	checkBoxes(t, true, []boxCase{
		{"as many as are tried", moving(steps(maxStepsHere), "animation:show 1s infinite")},
		{"many that are not in use", moving(steps(90), "color:#222")},
	})
	three := `<style>@keyframes a{to{opacity:.9}}@keyframes b{to{color:#222}}@keyframes c{to{scale:1.1}}</style>`
	checkBoxes(t, false, []boxCase{
		{"more than are tried", moving(steps(maxStepsHere+1), "animation:show 1s infinite")},
		{"more animations than are tried", three + `<p style="animation:a 1s infinite,b 1s infinite,c 1s infinite">MARKER</p>`},
	})
	many := strings.Repeat(`<p class="note">MARKER</p>`, 20000)
	if text, removed := HTML(moving(steps(maxStepsHere), "animation:show 1s infinite") + many); text != "" || !removed {
		t.Errorf("a message with too much work: %d bytes, removed %v", len(text), removed)
	}
}
