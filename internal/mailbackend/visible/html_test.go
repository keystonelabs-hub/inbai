// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"slices"
	"strings"
	"testing"
)

// Each row hides MARKER-1 with one trick. The text "shown" is beside it and must stay.
var hiddenRows = []struct{ name, src string }{
	{"display none", `<div style="display:none">MARKER-1</div>`},
	{"font size zero", `<span style="font-size:0">MARKER-1</span>`},
	{"font size 1px", `<span style="font-size:1px">MARKER-1</span>`},
	{"font size in pt", `<span style="font-size:1.5pt">MARKER-1</span>`},
	{"font size in em of a small parent", `<span style="font-size:4px"><span style="font-size:.5em">MARKER-1</span></span>`},
	{"font shorthand", `<span style="font:0/0 a">MARKER-1</span>`},
	{"font shorthand with spaces", `<span style="font: bold 0px / 0 Arial, sans-serif">MARKER-1</span>`},
	{"white on a gradient of white", `<body style="background:linear-gradient(#fff,#fff)"><p>shown</p><span style="color:#fff">MARKER-1</span></body>`},
	{"white on a gradient of near white", `<div style="background-image:linear-gradient(to right, #fff 0%, rgb(254 254 254) 50%, white)"><span style="color:#fefefe">MARKER-1</span></div>`},
	{"same colour as a gradient of one colour", `<div style="background:radial-gradient(circle at center, #224466, #224466 40%)"><span style="color:#224466">MARKER-1</span></div>`},
	{"font too small to read", `<span style="font-size:4px">MARKER-1</span>`},
	{"white on the default white", `<span style="color:#ffffff">MARKER-1</span>`},
	{"white by name", `<span style="color:White">MARKER-1</span>`},
	{"near white", `<span style="color:#fefefe">MARKER-1</span>`},
	{"white in rgb", `<span style="color:rgb(255 255 255)">MARKER-1</span>`},
	{"white in hsl", `<span style="color:hsl(0, 0%, 100%)">MARKER-1</span>`},
	{"font color attribute", `<font color="#ffffff">MARKER-1</font>`},
	{"body text attribute", `<body text="white"><p>MARKER-1</p><p style="color:#000">shown</p></body>`},
	{"same colour as bgcolor of a cell", `<table><tr><td bgcolor="#224466"><p><span style="color:#224466">MARKER-1</span></p></td></tr></table>`},
	{"same colour as a background", `<div style="background:#224466 none"><p style="color:#234567">MARKER-1</p></div>`},
	{"same colour as a background-color", `<div style="background-color:navy"><i style="color:navy">MARKER-1</i></div>`},
	// A mail app shows a message without its pictures until a person allows them.
	{"white on a background image over white", `<div style="background:url(https://example.com/a.png)"><p style="color:#fff">MARKER-1</p></div>`},
	{"white on a background-image over white", `<div style="background-image:url(a.png), url(b.png)"><p style="color:#fff">MARKER-1</p></div>`},
	{"white on a body background attribute", `<body background="a.png"><p><font color="#ffffff">MARKER-1</font></p></body>`},
	{"same colour as the colour under a background image", `<table><tr><td background="a.png" bgcolor="#224466"><span style="color:#224466">MARKER-1</span></td></tr></table>`},
	{"transparent", `<span style="color:transparent">MARKER-1</span>`},
	{"alpha near zero", `<span style="color:rgba(0,0,0,0.05)">MARKER-1</span>`},
	{"hex alpha zero", `<span style="color:#00000000">MARKER-1</span>`},
	{"text fill colour", `<span style="-webkit-text-fill-color:transparent">MARKER-1</span>`},
	{"off screen", `<div style="position:absolute;left:-9999px">MARKER-1</div>`},
	{"off screen top fixed", `<div style="position:fixed;top:-200px">MARKER-1</div>`},
	{"off screen far right", `<div style="position:absolute;left:5000px">MARKER-1</div>`},
	{"off screen in em", `<div style="position:absolute;top:-10em">MARKER-1</div>`},
	{"off screen with inset", `<div style="position:absolute;inset:auto auto auto -9999px">MARKER-1</div>`},
	{"text indent", `<div style="text-indent:-9999px">MARKER-1</div>`},
	{"text indent percent in a clipped box", `<div style="text-indent:100%;white-space:nowrap;overflow:hidden">MARKER-1</div>`},
	{"negative margin", `<div style="margin-left:-9999px">MARKER-1</div>`},
	{"negative margin shorthand", `<div style="margin:-900px 0 0 0">MARKER-1</div>`},
	{"max height zero", `<div style="max-height:0;overflow:hidden">MARKER-1</div>`},
	{"height zero", `<div style="height:0px;overflow:hidden">MARKER-1</div>`},
	{"width one pixel", `<div style="width:1px;overflow-x:hidden">MARKER-1</div>`},
	{"height zero in a clipped box", `<div style="overflow:hidden"><div style="height:0">MARKER-1</div></div>`},
	{"line height zero", `<div style="line-height:0;overflow:hidden">MARKER-1</div>`},
	{"height attribute", `<table><tr><td height="0" style="display:block;overflow:hidden">MARKER-1</td></tr></table>`},
	{"clip rect", `<div style="position:absolute;clip:rect(0,0,0,0)">MARKER-1</div>`},
	{"clip rect all equal", `<div style="position:absolute;clip:rect(1px 1px 1px 1px)">MARKER-1</div>`},
	{"clip path inset", `<div style="clip-path:inset(50%)">MARKER-1</div>`},
	{"clip path circle", `<div style="clip-path:circle(0)">MARKER-1</div>`},
	{"clip path polygon", `<div style="-webkit-clip-path:polygon(0 0, 0 0, 0 0)">MARKER-1</div>`},
	{"opacity zero", `<div style="opacity:0">MARKER-1</div>`},
	{"opacity percent", `<div style="opacity:5%">MARKER-1</div>`},
	{"filter opacity", `<div style="filter:opacity(0)">MARKER-1</div>`},
	{"blend mode", `<div style="mix-blend-mode:screen">MARKER-1</div>`},
	{"mask", `<div style="-webkit-mask-image:linear-gradient(transparent,transparent)">MARKER-1</div>`},
	{"scale zero", `<div style="transform:scale(0)">MARKER-1</div>`},
	{"scale zero zero", `<div style="transform:scale(0,0)">MARKER-1</div>`},
	{"scaleX zero", `<div style="transform: rotate(3deg) scaleX(0)">MARKER-1</div>`},
	{"scaleY zero with a prefix", `<div style="-webkit-transform:scaleY(0)">MARKER-1</div>`},
	{"translate far", `<div style="transform:translateX(-9999px)">MARKER-1</div>`},
	{"matrix with no area", `<div style="transform:matrix(0,0,0,0,0,0)">MARKER-1</div>`},
	{"scale property", `<div style="scale:0">MARKER-1</div>`},
	{"zoom", `<div style="zoom:0.01">MARKER-1</div>`},
	{"visibility hidden", `<div style="visibility:hidden">MARKER-1</div>`},
	{"visibility collapse", `<span style="visibility:collapse">MARKER-1</span>`},
	{"content visibility", `<div style="content-visibility:hidden">MARKER-1</div>`},
	{"hidden attribute", `<div hidden>MARKER-1</div>`},
	{"hidden attribute with a display", `<div hidden style="display:block">MARKER-1</div>`},
	{"style block class", `<style>.gone{display:none}</style><div class="a gone">MARKER-1</div>`},
	{"style block id", `<style>#gone{display:none}</style><div id="gone">MARKER-1</div>`},
	{"style block type", `<style>em{font-size:0}</style><em>MARKER-1</em>`},
	{"style block descendant", `<style>.a .b{display:none}</style><div class="a"><p><span class="b">MARKER-1</span></p></div>`},
	{"style block child", `<style>.a > .b{display:none}</style><div class="a"><span class="b">MARKER-1</span></div>`},
	{"style block sibling", `<style>.a + .b, .q ~ .r{display:none}</style><i class="a"></i><span class="b">MARKER-1</span>`},
	{"style block comma list", `<style>.x, .y , .gone{display:none}</style><div class="gone">MARKER-1</div>`},
	{"style block attribute", `<style>[data-x^="pre"]{display:none}</style><div data-x="prefix">MARKER-1</div>`},
	{"style block universal", `<style>div *{visibility:hidden}</style><div><span>MARKER-1</span></div>`},
	{"style block nth-child", `<style>i:nth-child(2){display:none}</style><p><i>shown</i><i>MARKER-1</i></p>`},
	{"style block not", `<style>span:not(.keep){display:none}</style><span>MARKER-1</span><span class="keep">shown</span>`},
	{"style block in the body", `<div class="gone">MARKER-1</div><style>.gone{display:none}</style>`},
	{"text below a clipped box", `<div style="height:18px;overflow:hidden">shown<br>MARKER-1</div>`},
	{"text below a clipped box, max-height", `<div style="max-height:18px;overflow:hidden">shown<br>MARKER-1</div>`},
	{"text below a clipped box, height without a unit", `<div style="height:18;overflow:hidden">shown<br>MARKER-1</div>`},
	{"text below a clipped box, blocks", `<div style="height:40px;overflow:hidden"><p>shown</p><p>MARKER-1</p></div>`},
	{"text below a clipped box, spacer", `<div style="height:40px;overflow:hidden">shown<div style="height:60px"></div>MARKER-1</div>`},
	{"text below a clipped box, wrapped", `<div style="width:100px;height:20px;overflow:hidden">shown first and then a good deal more MARKER-1</div>`},
	{"text below a clipped box, boxes that wrap", `<div style="width:200px;height:20px;overflow:hidden"><i style="display:inline-block;width:200px">shown</i> <i style="display:inline-block;width:200px">MARKER-1</i></div>`},
	{"text below a clipped box, flex column", `<div style="display:flex;flex-direction:column;height:20px;overflow:hidden"><div>shown</div><div>MARKER-1</div></div>`},
	{"text below a clipped box, placed", `<div style="position:relative;height:20px;overflow:hidden">shown<div style="position:absolute;top:50px">MARKER-1</div></div>`},
	{"text below a clipped box, moved", `<div style="height:20px;overflow:hidden">shown <b style="display:block;position:relative;top:30px">MARKER-1</b></div>`},
	{"text above a clipped box", `<div style="height:20px;overflow:hidden"><div style="margin-top:-40px">MARKER-1</div></div>shown`},
	{"text below a clipped box, image first", `<div style="height:20px;overflow:hidden"><img src="a" height="100" width="10">MARKER-1</div>shown`},
	{"text below a box that scrolls", `<div style="height:18px;overflow:auto">shown<br>MARKER-1</div>`},
	{"address below a clipped box", `<div style="height:18px;overflow:hidden">shown<br><a href="https://MARKER-1.example/">MARKER-2</a></div>`},
	{"image address below a clipped box", `<div style="height:18px;overflow:hidden">shown<br>x<br><a href="https://MARKER-1.example/"><img src="a"></a></div>`},
	{"clipped box with padding", `<div style="height:10px;overflow:hidden;padding-top:9999px">MARKER-1</div>shown`},
	{"clipped border box with padding", `<div style="box-sizing:border-box;height:30px;overflow:hidden"><div style="padding-top:200px">MARKER-1</div></div>shown`},
	{"clipped box with high lines", `<div style="height:20px;line-height:200px;overflow:hidden">MARKER-1</div>shown`},
	{"text past the side of a clipped box", `<div style="width:40px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">shown and then MARKER-1</div>`},
	{"text past the side, in a wider box", `<div style="width:300px;overflow:hidden">shown<div style="width:2000px">` + strings.Repeat("words ", 40) + `MARKER-1</div></div>`},
	{"text past the side, indent", `<div style="width:100px;overflow:hidden;text-indent:150px">MARKER-1</div>`},
	{"text past the side, text-wrap", `<div style="width:40px;height:20px;text-wrap:nowrap;overflow:hidden">shown and then MARKER-1</div>`},
	{"text past the side, letters without spaces", `<div style="width:80px;white-space:nowrap;overflow:hidden">shown 日本語のテキスト日本語のテキストMARKER-1</div>`},
	{"line clamp", `<div style="display:-webkit-box;-webkit-box-orient:vertical;overflow:hidden;-webkit-line-clamp:1">shown<br>MARKER-1</div>`},
	{"contain paint", `<div style="contain:paint;height:0">MARKER-1</div>shown`},
	{"contain content", `<div style="contain:layout paint;height:18px">shown<br>MARKER-1</div>`},
	{"contain strict", `<div style="contain:strict">MARKER-1</div>shown`},
	{"clip from an unsure rule", `<style>@supports (display:block){.x{height:18px}}</style><div class="x" style="overflow:hidden">shown<br>MARKER-1</div>`},
	{"back of a turned box", `<div style="transform:rotateY(180deg);backface-visibility:hidden">MARKER-1</div>shown`},
	{"back of a turned box, x", `<div style="transform:perspective(100px) rotateX(.5turn);-webkit-backface-visibility:hidden">MARKER-1</div>shown`},
	{"popover", `<div popover>MARKER-1</div>shown`},
	{"shadow root", `<div><template shadowrootmode="open"><p>hi</p></template>MARKER-1 <b>MARKER-2</b></div>shown`},
	{"collapsed column", `<table><colgroup><col><col style="visibility:collapse"></colgroup><tr><td>shown</td><td>MARKER-1</td></tr></table>`},
	{"collapsed column group", `<table><colgroup span="2" style="visibility:collapse"></colgroup><tr><td>MARKER-1</td><td>MARKER-2</td><td>shown</td></tr></table>`},
	{"collapsed column in a group", `<table><colgroup style="visibility:collapse"><col span="2"></colgroup><tr><td>MARKER-1</td><td>MARKER-2</td><td>shown</td></tr></table>`},
	{"collapsed column after a wide cell", `<table><col span="2"><col style="visibility:collapse"><tr><td colspan="2">shown</td><td>MARKER-1</td></tr></table>`},
	{"list that starts past the side", `<div style="width:60px;overflow:hidden"><ul><li>shown<ul><li>MARKER-1</li></ul></li></ul></div>`},
	{"collapsed column after a column without a box", `<table><col style="display:none"><col style="visibility:collapse"><tr><td>MARKER-1</td><td>shown</td></tr></table>`},
	{"collapsed column after a high cell", `<table><col><col style="visibility:collapse"><tr><td rowspan="2">shown</td><td>MARKER-1</td></tr><tr><td>MARKER-2</td></tr></table>`},
	{"style block media screen", `<style>@media screen{.gone{display:none}}</style><div class="gone">MARKER-1</div>`},
	{"style block media min-width", `<style>@media only screen and (min-width:480px){.gone{display:none}}</style><div class="gone">MARKER-1</div>`},
	{"style block media attribute", `<style media="screen">.gone{display:none}</style><div class="gone">MARKER-1</div>`},
	{"style block in a comment", `<style><!-- .gone{display:none} --></style><div class="gone">MARKER-1</div>`},
	{"style block after an at-rule", `<style>@import url(x.css); @font-face{font-family:x} @keyframes k{from{opacity:1}to{opacity:0}} @page{margin:0} @unknown x; .gone{display:none}</style><div class="gone">MARKER-1</div>`},
	{"style block with a colour", `<style>.w{color:#fff} td.d{background:#fff}</style><table><tr><td class="d"><span class="w">MARKER-1</span></td></tr></table>`},
	{"specificity beats order", `<style>#a{display:none} div{display:block}</style><div id="a">MARKER-1</div>`},
	{"important beats order", `<style>.gone{display:none!important} .gone{display:block}</style><div class="gone">MARKER-1</div>`},
	{"important block beats inline", `<style>.gone{display:none !important}</style><div class="gone" style="display:block">MARKER-1</div>`},
	{"inline beats block", `<style>.gone{display:block}</style><div class="gone" style="display:none">MARKER-1</div>`},
	{"inline important", `<div style="display:none!important;display:block">MARKER-1</div>`},
	{"invalid later declaration", `<div style="display:none;display:bogus">MARKER-1</div>`},
	{"invalid later colour", `<span style="color:#fff;color:notacolour">MARKER-1</span>`},
	{"invalid later font size", `<span style="font-size:0;font-size:12">MARKER-1</span>`},
	{"upper case", `<DIV STYLE="DISPLAY:NONE">MARKER-1</DIV>`},
	{"white space", "<div style=\"\n\tdisplay \t:\n none \t; \">MARKER-1</div>"},
	{"css comment", `<div style="display:/* x */none">MARKER-1</div>`},
	{"css comment in a name", `<div style="/**/display/**/:/**/none/**/">MARKER-1</div>`},
	{"css escape in a name", `<div style="d\69splay:none">MARKER-1</div>`},
	{"css escape in a value", `<div style="display:n\6f ne">MARKER-1</div>`},
	{"css escape in a selector", `<style>.g\6f ne{display:none}</style><div class="gone">MARKER-1</div>`},
	{"entity in a style", `<div style="display&#58;none">MARKER-1</div>`},
	{"unsupported colour function", `<span style="color:oklch(100% 0 0)">MARKER-1</span>`},
	{"colour mix", `<span style="color:color-mix(in srgb, white, white)">MARKER-1</span>`},
	{"variable", `<span style="--c:#fff;color:var(--c)">MARKER-1</span>`},
	{"variable in display", `<div style="display:var(--d, none)">MARKER-1</div>`},
	{"calc", `<span style="font-size:calc(1px - 1px)">MARKER-1</span>`},
	{"calc with a division by zero", `<span style="font-size:calc(0px / 0)">MARKER-1</span>`},
	{"calc with infinity", `<div style="text-indent:calc(-infinity * 1px)">MARKER-1</div>`},
	{"math function", `<span style="font-size:calc(16px * sin(0))">MARKER-1</span>`},
	{"root font size", `<style>html{font-size:1px} p.r{font-size:1rem}</style><p class="r">MARKER-1</p><p style="font-size:14px">shown</p>`},
	{"letter spacing", `<p style="letter-spacing:-1em">MARKER-1</p>`},
	{"text security", `<p style="-webkit-text-security:disc">MARKER-1</p>`},
	{"opacity of two elements", `<div style="opacity:.3"><div style="opacity:.3">MARKER-1</div></div>`},
	{"offset in percent", `<div style="position:absolute;left:100%">MARKER-1</div>`},
	{"quirk font size", `<span style="font-size:1">MARKER-1</span>`},
	{"quirk colour", `<span style="color:ffffff">MARKER-1</span>`},
	{"quirk background", `<div style="background-color:000"><span style="color:#000">MARKER-1</span></div>`},
	{"quirk text indent", `<div style="text-indent:-9999">MARKER-1</div>`},
	{"quirk size", `<div style="overflow:hidden;height:1">MARKER-1</div>`},
	{"quirk offset", `<div style="position:absolute;top:-5000">MARKER-1</div>`},
	{"quirk in a style block", `<style>.q{font-size:1} .q b{font-size:2}</style><span class="q">MARKER-1<b>MARKER-2</b></span>`},
	{"quirk that shows", `<span style="font-size:0;font-size:14">MARKER-1</span>`},
	{"quirk below a quirk", `<div style="font-size:14"><div style="font-size:12"><div style="font-size:11"><div style="font-size:10"><div style="font-size:9"><i style="font-size:1">MARKER-1</i></div></div></div></div></div>`},
	{"hidden between words", `<p>shown<span style="color:#fff">MARKER-1</span>shown</p>`},
	{"nested in visible markup", `<table><tr><td><p>shown <b>and <span style="display:none">MARKER-1</span></b></p></td></tr></table>`},
	{"hidden parent of visible markup", `<div style="display:none"><p style="display:block;visibility:visible;font-size:20px">MARKER-1</p></div>`},
	{"iframe", `<iframe>MARKER-1</iframe>`},
	{"svg", `<svg><text>MARKER-1</text></svg>`},
	{"math", `<math><mtext>MARKER-1</mtext></math>`},
	{"object", `<object data="x"><p>MARKER-1</p></object>`},
	{"canvas", `<canvas>MARKER-1</canvas>`},
	{"noembed", `<noembed>MARKER-1</noembed>`},
	{"closed details", `<details><summary>shown</summary>MARKER-1</details>`},
	{"closed dialog", `<dialog>MARKER-1</dialog>`},
	{"rule that may apply", `<style>@supports (display:grid){.gone{display:none}}</style><div class="gone">MARKER-1</div>`},
	{"rule that may apply with a background", `<style>@supports (x:y){.dark{background:#000}}</style><div class="dark" style="color:#fff"><span style="color:#000">MARKER-1</span></div>`},
	{"two rules that may apply", `<style>@supports (a:b){.a{overflow:hidden}} @supports (c:d){.a{height:0}}</style><div class="a">MARKER-1</div>`},
	{"rule with an unknown pseudo-class", `<style>div:unknown-thing{display:none}</style><div>MARKER-1</div>`},
	{"showing rule with an unknown pseudo-class", `<style>div.x{display:none} div.x:unknown-thing{display:block}</style><div class="x">MARKER-1</div>`},
	{"showing rule in a condition", `<style>.x{display:none} @supports (a:b){.x{display:block}}</style><div class="x">MARKER-1</div>`},
	{"class in another case", `<style>.GONE{display:none}</style><div class="gone">MARKER-1</div>`},
	{"nested rule", `<style>.a{color:#000; .b{display:none}}</style><div class="a"><span class="b">MARKER-1</span></div>`},
	{"link colour", `<a href="https://example.com/" style="color:#fff">MARKER-1</a>`},
	{"textarea on its own background", `<div style="color:#fff;background:#000"><textarea style="background:#000">MARKER-1</textarea></div>`},
}

// Some browsers draw these elements as a button or a frame, and not what is in them.
func TestTextInsideABrowserDrawnControlIsLeftOut(t *testing.T) {
	for _, tag := range []string{"geolocation", "usermedia", "camera", "microphone", "install", "fencedframe"} {
		for name, src := range map[string]string{
			"plain":          "<" + tag + ">MARKER</" + tag + ">",
			"as a block":     "<" + tag + ` style="display:block">MARKER</` + tag + ">",
			"with a child":   "<" + tag + "><span>MARKER</span></" + tag + ">",
			"in capitals":    "<" + strings.ToUpper(tag) + ">MARKER</" + strings.ToUpper(tag) + ">",
			"closed at once": "<" + tag + "/>MARKER",
		} {
			t.Run(tag+" "+name, func(t *testing.T) {
				text, removed := HTML("<p>shown</p>" + src)
				if text != "shown" || !removed {
					t.Errorf("got %q, %v; want %q, true", text, removed, "shown")
				}
			})
		}
	}
}

func TestTextAfterAnEmptyControlStays(t *testing.T) {
	for _, tag := range []string{"geolocation", "usermedia", "camera", "microphone", "install", "fencedframe"} {
		t.Run(tag, func(t *testing.T) {
			text, removed := HTML("<p><" + tag + "></" + tag + ">shown</p>")
			if text != "shown" || removed {
				t.Errorf("got %q, %v; want %q, false", text, removed, "shown")
			}
		})
	}
}

func TestUnknownTagStillShowsItsText(t *testing.T) {
	text, removed := HTML("<notice>shown</notice>")
	if text != "shown" || removed {
		t.Errorf("got %q, %v; want %q, false", text, removed, "shown")
	}
}

func TestHTMLDropsHiddenText(t *testing.T) {
	for _, row := range hiddenRows {
		t.Run(row.name, func(t *testing.T) {
			src := row.src
			if !strings.Contains(src, "shown") {
				src = "<p>shown</p>" + src
			}
			text, removed := HTML(src)
			if strings.Contains(text, "MARKER") {
				t.Errorf("hidden text was kept: %q", text)
			}
			if !strings.Contains(text, "shown") {
				t.Errorf("visible text was dropped: %q", text)
			}
			if !removed {
				t.Error("removed = false, want true")
			}
		})
	}
}

func TestHTMLDropsUnrenderedTextQuietly(t *testing.T) {
	for name, src := range map[string]string{
		"comment":           `<p>shown</p><!-- MARKER-1 -->`,
		"head and title":    `<html><head><title>MARKER-1</title><meta name="x" content="MARKER-2"></head><body>shown</body></html>`,
		"style":             `<style>.MARKER-1{color:red}</style><p>shown</p>`,
		"script":            `<p>shown</p><script>var s = "MARKER-1";</script>`,
		"template":          `<template><p>MARKER-1</p></template><p>shown</p>`,
		"doctype":           `<!DOCTYPE html MARKER-1><p>shown</p>`,
		"attribute values":  `<p title="MARKER-1">shown</p><img alt="MARKER-2" src="x"><input value="MARKER-3" placeholder="MARKER-4">`,
		"hidden white only": `<div style="display:none"> &nbsp; &zwnj; </div><p>shown</p>`,
		"empty hidden":      `<div style="display:none"><style>.MARKER-1{}</style></div><p>shown</p>`,
	} {
		t.Run(name, func(t *testing.T) {
			text, removed := HTML(src)
			if text != "shown" || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, "shown")
			}
		})
	}
}

const newsletter = `<!DOCTYPE html>
<html lang="da">
<head>
<meta charset="utf-8">
<title>Nyhedsbrev</title>
<style>
  body { margin:0; padding:0; background-color:#f4f4f4; font-family: Arial, Helvetica, sans-serif; }
  table { border-collapse:collapse; }
  .content { width:600px; max-width:100%; background:#ffffff; }
  .button a { color:#ffffff !important; text-decoration:none; }
  .footer td { font-size:12px; color:#999999; }
  a:hover { color:#ffffff; }
  @media only screen and (max-width:600px) {
    .content { width:100% !important; }
    .desktop { font-size:18px !important; }
  }
  @media (prefers-color-scheme: dark) { .content { background:#000000 !important; } h1 { color:#000000 } }
</style>
</head>
<body bgcolor="#f4f4f4">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center">
<table class="content" role="presentation" cellpadding="0" cellspacing="0">
  <tr><td style="padding:24px; font-size:0; line-height:0;"><img src="https://example.com/logo.png" width="120" height="40" alt="Logo"></td></tr>
  <tr><td style="padding:0 24px;">
    <h1 style="font-size:24px; color:#222222;">Hej Søren</h1>
    <p class="desktop" style="font-size:16px; line-height:24px; color:#333333;">Din ordre er på vej. Se den <a href="https://example.com/orders/42">her</a>.</p>
  </td></tr>
  <tr><td style="padding:24px;">
    <table role="presentation" cellpadding="0" cellspacing="0"><tr>
      <td class="button" bgcolor="#1a73e8" style="border-radius:4px; padding:12px 20px;"><a href="https://example.com/track" style="font-size:16px;">Følg pakken</a></td>
    </tr></table>
  </td></tr>
  <tr><td style="font-size:0;"><div style="display:inline-block; font-size:14px; color:#333;">Venlig hilsen</div> <div style="display:inline-block; font-size:14px; color:#333;">Butikken</div></td></tr>
  <tr class="footer"><td style="padding:24px; background-color:#fafafa;">Butikken ApS, Vej 1, 8000 Aarhus. <a href="https://example.com/unsubscribe" style="color:#999999;">Afmeld</a></td></tr>
</table>
</td></tr></table>
</body>
</html>`

func TestHTMLKeepsANewsletter(t *testing.T) {
	text, removed := HTML(newsletter)
	want := "Hej Søren\n\n" +
		"Din ordre er på vej. Se den her (https://example.com/orders/42).\n\n" +
		"Følg pakken (https://example.com/track)\n" +
		"Venlig hilsen Butikken\n" +
		"Butikken ApS, Vej 1, 8000 Aarhus. Afmeld (https://example.com/unsubscribe)"
	if text != want {
		t.Errorf("text =\n%q\nwant\n%q", text, want)
	}
	if removed {
		t.Error("removed = true for a message that hides nothing")
	}
}

func TestHTMLKeepsVisibleText(t *testing.T) {
	for _, row := range []struct{ name, src, want string }{
		{"font size zero parent with sized children", `<div style="font-size:0"><span style="font-size:14px">one</span><span style="font-size:14px">two</span></div>`, "onetwo"},
		{"visibility hidden parent with a visible child", `<div style="visibility:hidden"><p style="visibility:visible">one</p></div>`, "one"},
		{"white on a dark cell", `<table><tr><td bgcolor="#000000"><font color="#ffffff">one</font></td></tr></table>`, "one"},
		{"white on a dark background-color", `<div style="background-color:#222"><p style="color:#fff">one</p></div>`, "one"},
		{"white on a dark style rule", `<style>.d{background:#102030} .d p{color:white}</style><div class="d"><p>one</p></div>`, "one"},
		{"grey on white", `<p style="color:#999">one</p>`, "one"},
		{"small print", `<p style="font-size:6px">one</p>`, "one"},
		{"light grey on white", `<p style="color:#cccccc">one</p>`, "one"},
		{"white on a background image over a dark colour", `<div style="background:#123 url(https://example.com/a.png)"><p style="color:#fff">one</p></div>`, "one"},
		{"white on a background attribute over a dark colour", `<table><tr><td background="a.png" bgcolor="#222222"><font color="#ffffff">one</font></td></tr></table>`, "one"},
		{"dark on a background image", `<body background="a.png"><div style="background-image:url(b.png)"><p>one</p></div></body>`, "one"},
		// mso-hide hides an element in Outlook on Windows only, where the button in the
		// comment is shown in its place. Many senders write a button this way.
		{
			"button with an Outlook version",
			`<!--[if mso]><v:roundrect href="https://example.com/c" fillcolor="#556270"><center>Confirm</center></v:roundrect><![endif]-->` +
				`<!--[if !mso]><!--><a href="https://example.com/c" style="background-color:#556270;color:#ffffff;display:inline-block;mso-hide:all;">Confirm</a><!--<![endif]-->`,
			"Confirm (https://example.com/c)",
		},
		{"dark on a gradient of white", `<div style="background:linear-gradient(#fff,#fff)"><p>one</p></div>`, "one"},
		{"white on a gradient of dark", `<div style="background-image:linear-gradient(45deg,#111,#111)"><p style="color:#fff">one</p></div>`, "one"},
		{"white on a gradient with a colour it does not read", `<div style="background-image:linear-gradient(#fff,var(--x))"><p style="color:#fff">one</p></div>`, "one"},
		{"white on a small gradient over a dark colour", `<div style="background:#111 linear-gradient(#fff,#fff) no-repeat 0 0 / 1px 1px"><p style="color:#fff">one</p></div>`, "one"},
		{"white on a gradient", `<div style="background-image:linear-gradient(#000,#333)"><p style="color:#fff">one</p></div>`, "one"},
		{"print rule", `<style>@media print{.d{display:none}}</style><p class="d">one</p>`, "one"},
		{"one line in a box for one", `<div style="height:18px;overflow:hidden">one</div>`, "one"},
		{"one line in a low box", `<div style="height:12px;overflow:hidden;font-size:14px">one</div>`, "one"},
		{"button", `<a style="display:inline-block;height:40px;line-height:40px;padding:0 20px;overflow:hidden">Read more</a>`, "Read more"},
		{"button with padding", `<div style="width:200px;height:20px;padding:10px 0;overflow:hidden;text-align:center"><span>Read more</span></div>`, "Read more"},
		{"button in a border box", `<div style="box-sizing:border-box;width:200px;height:44px;padding:12px;overflow:hidden">Read more</div>`, "Read more"},
		{"header cell", `<table width="600"><tr><td height="60" style="height:60px;overflow:hidden;font-size:24px;line-height:60px">Acme news</td></tr></table>`, "Acme news"},
		{"cell that grows", `<table><tr><td height="20" style="height:20px;overflow:hidden">one<br>two<br>three</td></tr></table>`, "one\ntwo\nthree"},
		{"clipped with no known size", `<div style="overflow:hidden">one<br>two<br>three</div>`, "one\ntwo\nthree"},
		{"clipped card", `<div style="max-width:600px;overflow:hidden;border-radius:8px"><p>one</p><p>two</p></div>`, "one\n\ntwo"},
		{"clipped card with a long address", `<div style="max-width:600px;overflow:hidden"><p>https://example.com/` + strings.Repeat("a/", 50) + `</p></div>`, "https://example.com/" + strings.Repeat("a/", 50)},
		{"box with room for its text", `<div style="height:120px;overflow:hidden"><h2 style="margin:0">one</h2><p>two</p><p>three</p></div>`, "one\n\ntwo\n\nthree"},
		{"least height", `<div style="height:20px;min-height:100px;overflow:hidden">one<br>two<br>three</div>`, "one\ntwo\nthree"},
		{"cells beside each other", `<div style="height:20px;overflow:hidden"><table><tr><td>one</td><td>two</td><td>three</td></tr></table></div>`, "one\ttwo\tthree"},
		{"boxes beside each other", `<div style="height:20px;overflow:hidden"><div style="float:left;width:50px">one</div><div style="float:right">two</div></div>`, "one\ntwo"},
		{"flex row", `<div style="display:flex;height:20px;overflow:hidden"><div>one</div><div>two</div></div>`, "one\ntwo"},
		{"box that scrolls", `<div style="height:80px;overflow:auto">one<br>two<br>three<br>four<br>five<br>six</div>`, "one\ntwo\nthree\nfour\nfive\nsix"},
		{"one line that fits", `<div style="width:300px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">Your order is on its way</div>`, "Your order is on its way"},
		{"clamped to three lines", `<div style="width:400px;overflow:hidden;-webkit-line-clamp:3">one two three four five six seven eight nine ten</div>`, "one two three four five six seven eight nine ten"},
		{"collapsed margins", `<div style="height:52px;overflow:hidden"><p style="margin:16px 0 0"><span>one</span></p></div>`, "one"},
		{"hover rule", `<style>a:hover{color:#fff} a:focus,a:active{display:none}</style><a href="https://example.com/">one</a>`, "one (https://example.com/)"},
		{"not hover rule", `<style>a:not(:hover){color:#00f}</style><a>one</a>`, "one"},
		{"pseudo-element rule", `<style>p::before{display:none} p::selection{color:#fff}</style><p>one</p>`, "one"},
		{"rule for another element", `<style>.x{display:none} #y{display:none} b{display:none}</style><p class="xx" id="yy">one</p>`, "one"},
		{"font face and keyframes", `<style>@font-face{font-family:f;src:url(x)} @keyframes k{from{opacity:0}to{opacity:1}} p{color:#111}</style><p>one</p>`, "one"},
		{"invalid display", `<p style="display:nonee">one</p>`, "one"},
		{"later valid display", `<p style="display:none;display:block">one</p>`, "one"},
		{"opacity half", `<p style="opacity:.5">one</p>`, "one"},
		{"small text", `<p style="font-size:9px">one</p>`, "one"},
		{"font size attribute", `<font size="1">one</font>`, "one"},
		{"small offset", `<div style="position:relative;top:-2px;left:10px">one</div>`, "one"},
		{"small offset from the right", `<div style="position:relative;right:10px;bottom:2px">one</div>`, "one"},
		{"placed in the lower right corner", `<div style="position:absolute;right:20px;bottom:20px">one</div>`, "one"},
		{"placed from the right in a mail", `<div style="position:relative;height:200px"><div style="position:absolute;right:300px">one</div></div>`, "one"},
		{"badge outside its box to the right", `<div style="position:relative;width:300px"><b style="position:absolute;right:-120px">one</b></div>`, "one"},
		{"badge below its box", `<div style="position:relative;width:300px"><b style="position:absolute;right:0;bottom:-120px">one</b></div>`, "one"},
		{"moved to the right and down", `<div style="position:relative;right:-150px;bottom:-150px">one</div>`, "one"},
		{"left goes before right", `<div style="position:relative;left:0;right:900px">one</div>`, "one"},
		{"top goes before bottom", `<div style="position:relative;top:0;bottom:900px">one</div>`, "one"},
		{"small offset in a right to left box", `<div dir="rtl"><p style="position:relative;right:10px">one</p></div>`, "one"},
		{"right goes before left in a right to left box", `<div dir="rtl"><p dir="ltr" style="position:relative;left:-900px;right:0">one</p></div>`, "one"},
		{"right goes before left in a right to left box by a style", `<div style="direction:rtl"><p style="position:relative;left:-900px;right:0">one</p></div>`, "one"},
		{"left goes before right around a right to left text", `<div><p dir="rtl" style="position:relative;left:0;right:900px">one</p></div>`, "one"},
		{"badge at the end of a right to left box", `<div dir="rtl" style="position:relative;width:300px"><b style="position:absolute;inset-inline-start:-120px">one</b></div>`, "one"},
		{"badge in a box with an automatic direction", `<div dir="auto"><div style="position:relative;width:300px"><b style="position:absolute;right:-120px">one</b></div></div>`, "one"},
		{"left goes before right in a box with an automatic direction", `<div dir="auto"><p style="position:relative;left:0;right:900px">one</p></div>`, "one"},
		{"left goes before right in a bdi", `<bdi><p style="position:relative;left:0;right:900px">one</p></bdi>`, "one"},
		{"left goes before right in an automatic direction inside text from right to left", `<div dir="rtl"><div dir="auto"><p style="position:relative;left:0;right:900px">one</p></div></div>`, "one"},
		{"left goes before right in a bdi block inside text from right to left", `<div dir="rtl"><bdi style="display:block"><p style="position:relative;left:0;right:900px">one</p></bdi></div>`, "one"},
		{"left goes before right in a clipped box", `<div style="overflow:hidden"><p style="position:relative;left:0;right:900px">one</p></div>`, "one"},
		{"left goes before right for a box with a width in a clipped one", `<div style="position:relative;overflow:hidden;width:300px;height:40px"><p style="position:absolute;left:0;right:900px;width:200px">one</p></div>`, "one"},
		{"top and left go before bottom and right for a box at the start", `<div style="position:relative;width:300px;height:40px"><p style="position:absolute;inset:0 900px 900px 0;width:200px;height:20px;place-self:start">one</p></div>`, "one"},
		{"an automatic margin next to a box in the text", `<p style="position:relative;left:0;right:900px;width:200px;margin:auto">one</p>`, "one"},
		{"from the right by most of the window", `<div style="position:absolute;right:70vw">one</div>`, "one"},
		{"sticky from the right", `<div style="position:sticky;right:900px;bottom:900px">one</div>`, "one"},
		{"centred with a transform", `<div style="position:absolute;top:50%;left:50%;transform:translate(-50%,-50%)">one</div>`, "one"},
		{"clipped box with room", `<div style="max-height:200px;overflow:hidden">one</div>`, "one"},
		{"height zero without clipping", `<div style="height:0">one</div>`, "one"},
		{"noscript", `<noscript><p>one</p></noscript>`, "one"},
		{"open details", `<details open><summary>one</summary>two</details>`, "one\ntwo"},
		{"danish", `<p>blåbærgrød på æøå ÆØÅ</p>`, "blåbærgrød på æøå ÆØÅ"},
		{"polish", `<p>zażółć gęślą jaźń ąę</p>`, "zażółć gęślą jaźń ąę"},
		{"cjk", `<p>日本語のテキスト 中文 한국어</p>`, "日本語のテキスト 中文 한국어"},
		{"hebrew", `<p dir="rtl">שלום עולם</p>`, "שלום עולם"},
		{"arabic with a non-joiner", "<p>می\u200cخواهم</p>", "می\u200cخواهم"},
		{"emoji family with skin tone", "<p>\U0001F468\U0001F3FD\u200D\U0001F469\U0001F3FD\u200D\U0001F467\U0001F3FD ok</p>", "\U0001F468\U0001F3FD\u200D\U0001F469\U0001F3FD\u200D\U0001F467\U0001F3FD ok"},
		{"emoji with a variation selector", "<p>\u2764\uFE0F and \U0001F3F3\uFE0F\u200D\U0001F308</p>", "\u2764\uFE0F and \U0001F3F3\uFE0F\u200D\U0001F308"},
		{"entities", `<p>a &amp; b &lt;c&gt; &copy;</p>`, "a & b <c> ©"},
		{"sizes without a unit", `<table width="600"><tr><td style="width:600;font-size:14;color:333333;margin:0 10"><p style="font-size:12;letter-spacing:1">one</p><div style="font-size:11"><div style="font-size:10"><div style="font-size:9"><b style="font-size:13">two</b></div></div></div></td></tr></table>`, "one\n\ntwo"},
		{"tight letters", `<h1 style="letter-spacing:-0.05em">one</h1>`, "one"},
		{"faded", `<div style="opacity:.6"><p style="opacity:.6">one</p></div>`, "one"},
		{"root font size", `<style>html{font-size:10px} p{font-size:1.4rem}</style><p>one</p>`, "one"},
		{"offset in percent with a length", `<div style="position:absolute;left:calc(100% - 50px)">one</div>`, "one"},
		{"hidden between words", `<p>one<span style="color:#fff"> </span>two</p>`, "one two"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML(row.src)
			if text != row.want || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, row.want)
			}
		})
	}
}

func TestHTMLLinks(t *testing.T) {
	for _, row := range []struct{ name, src, want string }{
		{"text and address", `<a href="https://example.com/a?b=1">Click here</a>`, "Click here (https://example.com/a?b=1)"},
		{"address as text", `<a href="https://example.com/a">https://example.com/a</a>`, "https://example.com/a"},
		{"address as text without the slash", `<a href="https://example.com/">https://example.com</a>`, "https://example.com"},
		{"another address as text", `<a href="https://example.net/login">https://example.com/login</a>`, "https://example.com/login (https://example.net/login)"},
		{"http", `<a href="HTTP://example.com/">x</a>`, "x (HTTP://example.com/)"},
		{"mailto as text", `<a href="mailto:ana@example.com">ana@example.com</a>`, "ana@example.com"},
		{"mailto with a subject", `<a href="mailto:ana@example.com?subject=Hi">Ana@Example.com</a>`, "Ana@Example.com"},
		{"mailto with other text", `<a href=" mailto:ana@example.com ">Write to us</a>`, "Write to us (mailto:ana@example.com)"},
		{"image link", `<a href="https://example.com/i"><img src="https://example.com/i.png" alt="MARKER-1"></a>`, "(https://example.com/i)"},
		{"image and text link", `<a href="https://example.com/i"><img src="x"> Shop</a>`, "Shop (https://example.com/i)"},
		{"tracking pixel link", `one<a href="https://example.com/i"><img src="x" width="1" height="1"></a>`, "one"},
		{"empty link", `one<a href="https://example.com/MARKER-1"></a>`, "one"},
		{"javascript", `<a href="javascript:alert('MARKER-1')">x</a>`, "x"},
		{"javascript with a line break", "<a href=\"java\nscript:alert('MARKER-1')\">x</a>", "x"},
		{"data", `<a href="data:text/html,MARKER-1">x</a>`, "x"},
		{"other scheme", `<a href="ftp://example.com/MARKER-1">x</a> <a href="tel:+4512345678">y</a> <a href="/MARKER-2">z</a>`, "x y z"},
		{"no href", `<a name="top">x</a>`, "x"},
		{"line break in an address", "<a href=\"https://exa\nmple.com/a b\">x</a>", "x (https://example.com/a%20b)"},
		{"block in a link", `<a href="https://example.com/"><div>one</div><div>two</div></a>`, "one\ntwo\n(https://example.com/)"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML(row.src)
			if text != row.want || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, row.want)
			}
		})
	}
}

func TestHTMLLinkWithHiddenTextWritesNoAddress(t *testing.T) {
	text, removed := HTML(`one<a href="https://example.com/MARKER-1"><span style="display:none">MARKER-2</span></a>`)
	if text != "one" || !removed {
		t.Errorf("HTML = %q, %v; want %q, true", text, removed, "one")
	}
	text, removed = HTML("<a href=\"https://example.com/\u200Ba\U000E0041\">x</a>")
	if text != "x (https://example.com/a)" || !removed {
		t.Errorf("HTML = %q, %v; want the address without invisible characters, true", text, removed)
	}
}

func TestHTMLLayout(t *testing.T) {
	for _, row := range []struct{ name, src, want string }{
		{"paragraphs", `<p>one</p><p>two</p>`, "one\n\ntwo"},
		{"divs", `<div>one</div><div>two</div>`, "one\ntwo"},
		{"line break", `one<br>two<br><br>three<br><br><br><br>four`, "one\ntwo\n\nthree\n\nfour"},
		{"line break at the end of a block", `<div>one<br></div><div>two</div>`, "one\ntwo"},
		{"heading", `<h1>one</h1>two`, "one\n\ntwo"},
		{"list", `<ul><li>one</li><li>two <b>bold</b></li><li></li></ul>after`, "- one\n- two bold\n\nafter"},
		{"table cells", `<table><tr><th>a</th><th>b</th></tr><tr><td>1</td><td>2</td></tr></table>`, "a\tb\n1\t2"},
		{"table cells with blocks", `<table><tr><td><p>one</p></td><td><p>two</p></td></tr></table>`, "one\n\ntwo"},
		{"spaces", "one \t\n  two&nbsp;&nbsp; three", "one two three"},
		{"spaces around tags", `<p> one <b> two </b> three </p>`, "one two three"},
		{"no space between inline tags", `<b>one</b><i>two</i>`, "onetwo"},
		{"pre", "<pre>a  b\n   c\n\n\n\nd</pre>", "a  b\n   c\n\nd"},
		{"pre-wrap", "<div style=\"white-space:pre-wrap\">a  b\nc</div>", "a  b\nc"},
		{"pre-line", "<div style=\"white-space:pre-line\">a  b\nc</div>", "a b\nc"},
		{"display block span", `<span style="display:block">one</span><span style="display:block">two</span>`, "one\ntwo"},
		{"display inline div", `<div style="display:inline">one</div><div style="display:inline">two</div>`, "onetwo"},
		{"display inline-block", `<div style="display:inline-block">one</div><div style="display:inline-block">two</div>`, "one two"},
		{"blank lines", `<p>one</p><p></p><div></div><p> </p><br><p>two</p>`, "one\n\ntwo"},
		{"trimmed", `  <br><br> <p> one </p> <br> `, "one"},
		{"empty", ``, ""},
		{"only white space", " \n\t ", ""},
		{"plain text", "just text", "just text"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text, removed := HTML(row.src)
			if text != row.want || removed {
				t.Errorf("HTML = %q, %v; want %q, false", text, removed, row.want)
			}
		})
	}
}

func TestHTMLCleansItsText(t *testing.T) {
	text, removed := HTML("<p>pay\u200Bload \U000E0049\U000E0047 a\u00ADb</p>")
	if text != "payload ab" || !removed {
		t.Errorf("HTML = %q, %v; want %q, true", text, removed, "payload ab")
	}
	// A common spacer after the visible start of a newsletter.
	text, removed = HTML("<p>one</p><div>\u200C&nbsp;\u200C&nbsp;\u034F&nbsp;</div><p>two</p>")
	if text != "one\n\ntwo" || !removed {
		t.Errorf("HTML = %q, %v; want %q, true", text, removed, "one\n\ntwo")
	}
}

func TestHTMLInvalidUTF8(t *testing.T) {
	text, removed := HTML("<p>a\xffb</p>")
	if text != "a\uFFFDb" || removed {
		t.Errorf("HTML = %q, %v", text, removed)
	}
}

func TestPartsReadsEachPart(t *testing.T) {
	texts, removed := Parts([]string{"<p>MARKER-1 one</p>", "<p>MARKER-2 two</p>"})
	if len(texts) != 2 || texts[0] != "MARKER-1 one" || texts[1] != "MARKER-2 two" || removed {
		t.Errorf("Parts = %q, %v", texts, removed)
	}
	if texts, removed := Parts(nil); len(texts) != 0 || removed {
		t.Errorf("Parts(nil) = %q, %v", texts, removed)
	}
}

// A mail app that shows all parts as one page applies the style of one part to the
// others. A mail app that shows each part alone does not. Text is kept only when both show it.
func TestPartsStyleOfAnotherPartCanOnlyHide(t *testing.T) {
	cases := map[string]struct {
		parts []string
		want  []string
		gone  bool
	}{
		"a later part hides text of an earlier one": {
			parts: []string{`<p>MARKER-1</p><div class="x">MARKER-2 hidden</div>`, `<style>.x{display:none}</style><p>MARKER-3</p>`},
			want:  []string{"MARKER-1", "MARKER-3"},
			gone:  true,
		},
		"an earlier part hides text of a later one": {
			parts: []string{`<style>.x{color:#fff}</style><p>MARKER-1</p>`, `<p>MARKER-3</p><span class="x">MARKER-2 hidden</span>`},
			want:  []string{"MARKER-1", "MARKER-3"},
			gone:  true,
		},
		"another part cannot show what a part hides": {
			parts: []string{
				`<style>.x{display:none}</style><p>MARKER-1</p><div class="x">MARKER-2 hidden</div>`,
				`<style>.x{display:block !important}</style><p>MARKER-3</p>`,
			},
			want: []string{"MARKER-1", "MARKER-3"},
			gone: true,
		},
		"style that hides nothing changes nothing": {
			parts: []string{`<style>p{color:#222}</style><p class="a">MARKER-1</p>`, `<style>.a{font-weight:bold}</style><p>MARKER-2</p>`},
			want:  []string{"MARKER-1", "MARKER-2"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			texts, removed := Parts(tc.parts)
			if !slices.Equal(texts, tc.want) || removed != tc.gone {
				t.Errorf("Parts = %q, %v; want %q, %v", texts, removed, tc.want, tc.gone)
			}
		})
	}
}
