// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

func TestHTMLClosedSelect(t *testing.T) {
	for _, tc := range []struct {
		name    string
		src     string
		want    string
		removed bool
	}{
		{
			name:    "no selected defaults to first option",
			src:     `<select><option>Small</option><option>Medium</option><option>Large</option></select>`,
			want:    "Small",
			removed: true,
		},
		{
			name:    "one selected",
			src:     `<select><option>Small</option><option selected>Medium</option><option>Large</option></select>`,
			want:    "Medium",
			removed: true,
		},
		{
			name:    "two selected last wins",
			src:     `<select><option selected>Small</option><option>Medium</option><option selected>Large</option></select>`,
			want:    "Large",
			removed: true,
		},
		{
			name:    "first disabled picks first enabled",
			src:     `<select><option disabled>Choose size</option><option>Small</option><option>Medium</option></select>`,
			want:    "Small",
			removed: true,
		},
		{
			name:    "all disabled falls back to first",
			src:     `<select><option disabled>Unavailable</option><option disabled>Sold out</option></select>`,
			want:    "Unavailable",
			removed: true,
		},
		{
			name:    "selected overrides disabled",
			src:     `<select><option disabled selected>Legacy</option><option>Current</option></select>`,
			want:    "Legacy",
			removed: true,
		},
		{
			name:    "optgroup label omitted and disabled optgroup respected",
			src:     `<select><optgroup label="Discontinued" disabled><option>Old Model</option></optgroup><optgroup label="Current"><option>Model A</option><option>Model B</option></optgroup></select>`,
			want:    "Model A",
			removed: true,
		},
		{
			name:    "label attribute shown instead of text content",
			src:     `<select><option label="US" selected>United States of America</option><option label="CA">Canada</option></select>`,
			want:    "US",
			removed: true,
		},
		{
			name:    "multiple emits all options",
			src:     `<select multiple><option>Red</option><option>Blue</option></select>`,
			want:    "Red\nBlue",
			removed: false,
		},
		{
			name:    "size 1 is closed",
			src:     `<select size="1"><option>One</option><option>Two</option></select>`,
			want:    "One",
			removed: true,
		},
		{
			name:    "size 4 is open",
			src:     `<select size="4"><option>One</option><option>Two</option><option>Three</option></select>`,
			want:    "One\nTwo\nThree",
			removed: false,
		},
		{
			name:    "empty first option emits nothing and flags removed",
			src:     `<select><option></option><option>Express</option><option>Standard</option></select>`,
			want:    "",
			removed: true,
		},
		{
			name:    "single option sets no flag",
			src:     `<select><option>Only choice</option></select>`,
			want:    "Only choice",
			removed: false,
		},
		{
			name:    "single option with empty second sets no flag",
			src:     `<select><option>Only choice</option><option>   </option></select>`,
			want:    "Only choice",
			removed: false,
		},
		{
			name:    "inline closed select stays on same line",
			src:     `<p>Size: <select><option>Small</option><option>Large</option></select> ok</p>`,
			want:    "Size: Small ok",
			removed: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if got != tc.want || removed != tc.removed {
				t.Errorf("HTML = %q, removed=%v; want %q, removed=%v", got, removed, tc.want, tc.removed)
			}
		})
	}
}

func TestHTMLSelectIntrinsicWidthAndOpenRows(t *testing.T) {
	t.Run("long hidden option widens closed select", func(t *testing.T) {
		src := `<div style="overflow:hidden;width:160px;white-space:nowrap">` +
			`<select><option selected>Ok</option><option>A very long hidden survey option label here</option></select>` +
			`MARKER</div>`
		got, removed := HTML(src)
		if strings.Contains(got, "MARKER") || !removed {
			t.Errorf("HTML = %q, removed=%v; want MARKER dropped with removed=true", got, removed)
		}
	})

	t.Run("open select with explicit height uses larger option font size", func(t *testing.T) {
		src := `<select size="4" style="height:40px;font-size:12px">` +
			`<option>First</option>` +
			`<option style="font-size:28px">Second</option>` +
			`<option>Third</option></select>`
		got, removed := HTML(src)
		if !strings.Contains(got, "First") {
			t.Errorf("expected First to be kept, got %q", got)
		}
		if strings.Contains(got, "Second") || strings.Contains(got, "Third") || !removed {
			t.Errorf("HTML = %q, removed=%v; want Second and Third dropped with removed=true", got, removed)
		}
	})

	t.Run("open select with plenty of height keeps all options", func(t *testing.T) {
		src := `<select size="4" style="height:120px;font-size:14px">` +
			`<option>First</option><option>Second</option><option>Third</option></select>`
		got, removed := HTML(src)
		if got != "First\nSecond\nThird" || removed {
			t.Errorf("HTML = %q, removed=%v; want all options with removed=false", got, removed)
		}
	})
}

func TestHTMLFormFieldHeightsAndPlacement(t *testing.T) {
	field := func(tag, style string) string {
		switch tag {
		case "input":
			return `<input style="` + style + `">`
		case "textarea":
			return `<textarea style="` + style + `"></textarea>`
		case "select":
			return `<select style="` + style + `"><option>One</option></select>`
		case "button":
			return `<button style="` + style + `">Go</button>`
		}
		panic(tag)
	}
	wrap := func(mode, inner, boxH string) string {
		switch mode {
		case "inline":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `">` + inner + `<div>MARKER</div></div>`
		case "block":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `">` + inner + `<div>MARKER</div></div>`
		case "float":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `">` + inner + `<div style="clear:both">MARKER</div></div>`
		case "flex":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `"><div style="display:flex">` + inner + `</div><div>MARKER</div></div>`
		case "grid":
			return `<div style="overflow:hidden;width:260px;height:` + boxH + `"><div style="display:grid">` + inner + `</div><div>MARKER</div></div>`
		}
		panic(mode)
	}
	modeStyle := func(mode string) string {
		switch mode {
		case "inline":
			return ""
		case "block":
			return "display:block;"
		case "float":
			return "float:left;"
		case "flex", "grid":
			return ""
		}
		panic(mode)
	}
	for _, tag := range []string{"input", "textarea", "select", "button"} {
		for _, mode := range []string{"inline", "block", "float", "flex", "grid"} {
			t.Run(tag+" "+mode+" plain fits", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)), "100px")
				got, removed := HTML(src)
				if !strings.Contains(got, "MARKER") || removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER kept with removed=false", got, removed)
				}
			})
			t.Run(tag+" "+mode+" height:40px cuts", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)+"height:40px"), "45px")
				got, removed := HTML(src)
				if strings.Contains(got, "MARKER") || !removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER dropped with removed=true", got, removed)
				}
			})
			t.Run(tag+" "+mode+" height:40px;padding:8px cuts", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)+"height:40px;padding:8px"), "60px")
				got, removed := HTML(src)
				if strings.Contains(got, "MARKER") || !removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER dropped with removed=true", got, removed)
				}
			})
			t.Run(tag+" "+mode+" height:40px;padding:8px fits", func(t *testing.T) {
				src := wrap(mode, field(tag, modeStyle(mode)+"height:40px;padding:8px"), "120px")
				got, removed := HTML(src)
				if !strings.Contains(got, "MARKER") || removed {
					t.Errorf("HTML = %q, removed=%v; want MARKER kept with removed=false", got, removed)
				}
			})
		}
	}

	for _, tc := range []struct {
		name    string
		src     string
		shown   bool
		removed bool
	}{
		{
			name:    "input min-height and border push text out",
			src:     `<div style="overflow:hidden;height:55px"><input style="min-height:40px;border:8px solid #ccc"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "button min-height and border push text out",
			src:     `<div style="overflow:hidden;height:55px"><button style="min-height:40px;border:8px solid #ccc">Go</button><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "input percent height inside cutting box drops following text",
			src:     `<div style="overflow:hidden;height:80px"><input style="height:50%"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "input var height inside cutting box drops following text",
			src:     `<div style="overflow:hidden;height:80px"><input style="height:var(--h)"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "input native appearance inside cutting box drops following text",
			src:     `<div style="overflow:hidden;height:80px"><input style="appearance:searchfield"><div>MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "low picture button with text moved up past it",
			src:     `<div style="overflow:hidden;width:300px;font:14px Arial"><div><input type="image" src="a.png" height="1"></div><div style="margin-top:-30px">MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "low picture button that is a block with text moved up past it",
			src:     `<div style="overflow:hidden;width:300px;font:14px Arial"><input type="image" src="a.png" height="1" style="display:block"><div style="margin-top:-24px">MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "low picture button with text that position moves up past it",
			src:     `<div style="overflow:hidden;width:300px;font:14px Arial"><div><input type="image" src="a.png" height="1"></div><div style="position:relative;top:-32px">MARKER</div></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "picture button with text below it keeps the text",
			src:     `<div style="overflow:hidden;width:300px;font:14px Arial"><input type="image" src="a.png" width="40" height="20"><p>MARKER</p></div>`,
			shown:   true,
			removed: false,
		},
		{
			name:    "file field with text a little higher keeps the text",
			src:     `<div style="overflow:hidden;width:300px;font:14px Arial"><p>Your picture</p><input type="file"><div style="margin-top:-4px">MARKER</div></div>`,
			shown:   true,
			removed: false,
		},
		{
			name:    "marquee in nowrap table cell drops following text",
			src:     `<div style="overflow:hidden;width:200px"><table><tr><td nowrap><marquee>Daily deals</marquee>MARKER</td></tr></table></div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "marquee in nowrap box drops following text",
			src:     `<div style="overflow:hidden;width:200px;white-space:nowrap"><marquee>Daily deals</marquee>MARKER</div>`,
			shown:   false,
			removed: true,
		},
		{
			name:    "marquee outside cutting box keeps text",
			src:     `<p><marquee>Daily deals</marquee> MARKER</p>`,
			shown:   true,
			removed: false,
		},
		{
			name:    "block input with full width and explicit height keeps following text when tall enough",
			src:     `<div style="overflow:hidden;height:120px"><input style="display:block;width:100%;height:40px"><div>MARKER</div></div>`,
			shown:   true,
			removed: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			if strings.Contains(got, "MARKER") != tc.shown {
				t.Errorf("HTML = %q, removed=%v; want MARKER shown=%v", got, removed, tc.shown)
			}
			if removed != tc.removed {
				t.Errorf("HTML = %q, removed=%v; want removed=%v", got, removed, tc.removed)
			}
		})
	}
}

// Every word starts with a letter that says what the three browsers do with it: k is kept and
// h is hidden.
func TestHTMLFormFieldsAreAsBigAsBrowsersDrawThem(t *testing.T) {
	box := func(style, inner string) string {
		return `<!doctype html><div style="font:14px Arial"><div style="overflow:hidden;width:300px;` + style + `">` + inner + `</div></div>`
	}
	up := func(px, word string) string { return `<div style="margin-top:-` + px + `px">` + word + `</div>` }
	for _, tc := range []struct{ name, src string }{
		// Text moved up over a field that is lower than was thought.
		{"picture button that floats", box("", `<input type="image" src="a.png" height="1" style="float:left"><div style="clear:both"></div>`+up("20", "h1"))},
		{"picture button that floats beside text", box("", `<input type="image" src="a.png" height="1" style="float:left"><div style="float:left;margin-top:-20px">h1</div>`)},
		{"checkbox with big letters", box("", `<div style="line-height:0"><input type="checkbox" style="font-size:60px;display:block"></div>`+up("40", "h1"))},
		{"radio button with big letters", box("", `<div style="line-height:0"><input type="radio" style="font-size:60px;display:block"></div>`+up("40", "h1"))},
		{"empty button", box("", `<button style="font-size:60px;display:block"></button>`+up("40", "h1"))},
		{"field in big text", box("", `<div style="font-size:60px;line-height:0"><input style="display:block"></div>`+up("50", "h1"))},
		{"menu with a high line", box("", `<select style="line-height:80px;display:block"><option>k1</option></select>`+up("50", "h1"))},
		{"list with a high line", box("", `<select size="2" style="line-height:80px;display:block"><option>k1</option></select>`+up("90", "h1"))},
		{"text area without edges", box("", `<textarea rows="2" style="border:0;padding:0;display:block"></textarea>`+up("54", "h1"))},
		{"field with a height that depends", box("", `<input style="height:min(1px,50vw);display:block">`+up("30", "h1"))},

		// Text that a field pushes down out of the box.
		{"button with a high line", box("height:60px", `<button style="line-height:70px;display:block">k1</button><div>h1</div>`)},
		{"button with lower lines in it", box("height:66px", `<button style="line-height:70px;border:0;padding:0"><b style="line-height:16px">k1</b></button><div>h1</div>`)},
		{"field with a high line", box("height:60px", `<input style="line-height:70px;display:block"><div>h1</div>`)},

		// Text beside a field that is wider or slimmer than was thought.
		{"date with text pulled left", box("", `<input type="date"><span style="margin-left:-150px">h1</span>`)},
		{"checkbox with text pulled over it", box("", `<input type="checkbox" style="margin-right:-90px"><span>h1</span>`)},
		{"two slim fields on a line", box("", `<div style="white-space:nowrap"><input type="checkbox"><input type="checkbox"><span style="margin-left:-90px">h1</span></div>`)},

		// Sizes that are said in an odd way.
		{"size with a letter after it", box("", `<input size="3x"><span style="margin-left:-100px">h1</span>`)},
		{"columns with letters after them", box("", `<textarea cols="3px"></textarea><span style="margin-left:-100px">h1</span>`)},
		{"rows with a letter after them", box("", `<textarea rows="1x" style="border:0;padding:0;display:block"></textarea>`+up("30", "h1"))},
		{"number that ends", box("", `<input type="number" min="0" max="9"><span style="margin-left:-100px">h1</span>`)},
		{"button with an empty word", box("", `<input type="submit" value=""><span style="margin-left:-60px">h1</span>`)},
		{"button without its own word", box("", `<input type="submit"><span style="margin-left:-118px">h1</span>`)},
		{"button with short lines", box("", `<input type="submit" value="a&#10;b&#10;c&#10;d&#10;e&#10;f&#10;g&#10;h"><span style="margin-left:-60px">h1</span>`)},
		{"text area with a height in percent", box("", `<div style="height:200px"><textarea rows="5" style="display:block;height:5%"></textarea>`+up("36", "h1")+`</div>`)},
		{"text area with a largest height in percent", box("", `<div style="height:200px"><textarea rows="5" style="display:block;max-height:10%"></textarea>`+up("45", "h1")+`</div>`)},
		{"list with a height in percent", box("", `<div style="height:200px"><select multiple style="display:block;height:calc(10px + 1%)"><option>k1</option></select>`+up("40", "h1")+`</div>`)},
		{"text area with more lines than rows", box("", `<textarea rows="2" style="display:block">k1`+"\n\n\n\n"+`</textarea>`+up("59", "h1"))},
		{"text area that grows by a rule in a layer", "<style>@layer a{textarea{field-sizing:content}}</style>" + box("height:100px", `<textarea style="display:block">k1`+"\n\n\n\n\n\n\n\n\n\n\n\n"+`</textarea><div>h1</div>`)},
		{"text area that grows by a nested rule", "<style>div{textarea{field-sizing:content}}</style>" + box("height:100px", `<textarea style="display:block">k1`+"\n\n\n\n\n\n\n\n\n\n\n\n"+`</textarea><div>h1</div>`)},
		{"text area out of sight that grows by a rule in a layer", "<style>@layer a{textarea{field-sizing:content}}</style>" + box("height:75px", `<textarea style="opacity:0">`+"\n\n\n\n\n\n\n\n\n\n"+`</textarea><div>h1</div>`)},
		{"text area with a zoom in a layer", "<style>@layer a{textarea{zoom:3}}</style>" + box("height:75px", `<textarea>`+"\n\n\n\n\n\n\n\n\n\n"+`</textarea><div>h1</div>`)},
		{"text beside a wide text area with a rule in a layer", "<style>@layer a{textarea{field-sizing:content}}</style>" + box("height:75px;white-space:nowrap", `<textarea style="width:800px;float:left"></textarea><div>h1</div>`)},
		{"button with a float in it", box("height:33px", `<button style="display:block;border:0;padding:0;font-size:30px"><span style="float:left">k1</span></button><div>h1</div>`)},

		// Text that is seen.
		{"words beside a picture button", box("height:200px", `<input type="image" src="a.png" width="40" height="20"> k1 k2`)},
		{"words beside a file field", box("", `<div style="white-space:nowrap"><input type="file"> k1</div>`)},
		{"words beside a slider", box("", `<input type="range"> k1 k2`)},
		{"words beside a colour field", box("", `<input type="color"> k1 k2`)},
		{"words below a file field", box("height:200px", `<input type="file"><p>k1 k2</p>`)},
		{"words below a slider and a colour field", box("height:200px", `<input type="range"><input type="color"><p>k1 k2</p>`)},
		{"words beside a field in a low box", box("height:30px", `<input size="5"> k1 k2`)},
		{"words beside a button in a low box", box("height:30px", `<input type="submit" value="Send"> k1 k2`)},
		{"words beside a size with a letter after it", box("", `<input size="3x"> k1 k2`)},
		{"words beside a number that ends", box("", `<input type="number" min="1" max="10"> k1 k2`)},
		{"words beside a button without its own word", box("", `<input type="submit"> k1 k2`)},
		{"words below a button of two lines", box("height:200px", `<input type="submit" value="Send&#10;now"><p>k1 k2</p>`)},
		{"words below a text area with many lines", box("height:200px", `<textarea rows="2">one`+"\n\n\n\n\n\n"+`</textarea><p>k1 k2</p>`)},
		{"words below a full text area", box("height:300px", `<div style="height:100px"><textarea style="height:100%"></textarea></div><p>k1 k2</p>`)},
		{"words below a button with a float in it", box("height:200px", `<button><span style="float:left">k1</span></button><p>k2 k3</p>`)},
		{"spacing around a button", box("width:150px", `<div style="letter-spacing:12px;white-space:nowrap"><button>k1 k2 k3 k4</button></div>`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, removed := HTML(tc.src)
			hides := strings.Contains(tc.src, ">h1")
			if removed != hides || strings.Contains(got, "h1") {
				t.Errorf("HTML = %q, removed=%v; want removed=%v and no h1", got, removed, hides)
			}
			for _, word := range []string{"k1", "k2", "k3", "k4"} { // near a hidden word it can be left out too
				if !hides && strings.Contains(tc.src, word) && !strings.Contains(got, word) {
					t.Errorf("HTML = %q; want %s in it", got, word)
				}
			}
		})
	}
}
