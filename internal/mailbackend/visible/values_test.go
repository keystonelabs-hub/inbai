// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestCSSWords(t *testing.T) {
	for _, row := range []struct{ src, want string }{
		{"0 5px  auto", "0|5px|auto"},
		{"0-5px", "0|-5px"},
		{"0+5px", "0|+5px"},
		{"1px+2px", "1px|+2px"},
		{"1.0.5", "1.0|.5"},
		{"1px.5px", "1px|.5px"},
		{"10%-5px", "10%|-5px"},
		{"0%auto", "0%|auto"},
		{"auto-5px", "auto-5px"},
		{"auto+5px", "auto|+5px"},
		{"1e3", "1e3"},
		{"1e-3", "1e-3"},
		{"1em", "1em"},
		{"1e", "1e"},
		{"10px5px", "10px5px"},
		{"0px-5px", "0px-5px"},
		{"0--5px", "0--5px"},
		{"a-b", "a-b"},
		{"#fff", "#fff"},
		{"solid#fff", "solid|#fff"},
		{"#fff#000", "#fff|#000"},
		{"scale(1)rotate(0)", "scale(1)|rotate(0)"},
		{"calc(1px + 2px)5px", "calc(1px + 2px)|5px"},
		{"5px(a b)", "5px|(a b)"},
		{"url(a b.png)red", "url(a b.png)|red"},
		{`0"a b"`, `0|"a b"`},
		{`"a) b"c`, `"a) b"|c`},
		{`calc(")")1px`, `calc(")")|1px`},
		{`a\ b c`, `a\ b|c`},
		{`a\(b c`, `a\(b|c`},
		{"12px/1", "12px/1"},
		{"12px/1 a", "12px/1|a"},
		{"a,b", "a,b"},
		{"a+calc(1px)", "a|+calc(1px)"},
		{"rgb(1 2 3)+min(1px)", "rgb(1 2 3)|+min(1px)"},
		{"1.px", "1|.px"},
		{"-", "-"},
		{"(a", "(a"},
		{`"a`, `"a`},
		{`a\`, `a\`},
		{"æ1 2", "æ1|2"},
		{"", ""},
	} {
		if got := strings.Join(cssWords(row.src, ""), "|"); got != row.want {
			t.Errorf("cssWords(%q) = %s, want %s", row.src, got, row.want)
		}
	}
	if got := strings.Join(cssWords("1 2,3/4,url(a,b)5", ",/"), "|"); got != "1|2|3|4|url(a,b)|5" {
		t.Errorf("with separators: %s", got)
	}
}

func TestCSSNumber(t *testing.T) {
	for _, row := range []struct {
		src  string
		want float64
		ok   bool
	}{
		{"0", 0, true},
		{"-0", 0, true},
		{"+1.5", 1.5, true},
		{".5", 0.5, true},
		{"1e3", 1000, true},
		{"1E-1", 0.1, true},
		{"1e999", mostNumber, true},
		{"-1e999", -mostNumber, true},
		{"4e38", mostNumber, true},
		{"1" + strings.Repeat("0", 400), mostNumber, true},
		{"1e-999", 0, true},
		{"", 0, false},
		{"1.", 0, false},
		{"1e", 0, false},
		{"+-1", 0, false},
		{"0x10", 0, false},
		{"1_0", 0, false},
		{"inf", 0, false},
		{"nan", 0, false},
		{"1px", 0, false},
	} {
		if got, ok := cssNumber(row.src); got != row.want || ok != row.ok {
			t.Errorf("cssNumber(%.20q) = %v, %v; want %v, %v", row.src, got, ok, row.want, row.ok)
		}
	}
	for v, want := range map[string]bool{
		"-1": true, "-0.1px": true, "-1e-3em": true, "-1e999px": true,
		"-0": false, "-0px": false, "-0.0%": false, "-0e5px": false, "0": false, "5px": false,
		"calc(-1px)": false, "auto": false, "-a": false, "": false,
	} {
		if belowZero(v) != want {
			t.Errorf("belowZero(%q) = %v", v, !want)
		}
	}
}

// Each row is one declaration in two ways that a browser takes as the same.
func TestDeclarationsWithoutSpaces(t *testing.T) {
	for _, row := range [][2]string{
		{"margin:0-5px", "margin:0 -5px"},
		{"margin:0+5px 1em+2px", "margin:0 5px 1em 2px"},
		{"margin:0%auto", "margin:0% auto"},
		{"margin:0/* gap */5px", "margin:0 5px"},
		{"margin:calc(1px + 2px)5px", "margin:calc(1px + 2px) 5px"},
		{"padding:5px+2px", "padding:5px 2px"},
		{"padding:-0", "padding:0"},
		{"padding:-0px 4px", "padding:0px 4px"},
		{"inset:0-5px", "inset:0 -5px"},
		{"overflow:clip/**/hidden", "overflow:clip hidden"},
		{"columns:2+5em", "columns:2 5em"},
		{"gap:1px+2px", "gap:1px 2px"},
		{"border:solid#fff 1px", "border:solid #fff 1px"},
		{"border-top:1px/**/solid", "border-top:1px solid"},
		{"border-width:1px+2px", "border-width:1px 2px"},
		{"border-width:-0", "border-width:0px"},
		{`font:12px"Arial"`, `font:12px "Arial"`},
		{`font:bold 12px/1"Arial"`, `font:bold 12px/1 "Arial"`},
		{"background:url(a.png)red", "background:url(a.png) red"},
		{"background:none#fff", "background:none #fff"},
		{"flex:1 1+5px", "flex:1 1 5px"},
		{"text-indent:-0px", "text-indent:0px"},
	} {
		got, want := parseDecls(stripComments(row[0]), nil), parseDecls(row[1], nil)
		if len(want) == 0 {
			t.Errorf("%s: is not read", row[1])
		}
		same := slices.EqualFunc(got, want, func(a, b decl) bool {
			a.v, b.v = strings.ReplaceAll(a.v, "+", ""), strings.ReplaceAll(b.v, "+", "")
			a.v, b.v = strings.TrimPrefix(a.v, "-0"), strings.TrimPrefix(b.v, "-0")
			return a.p == b.p && strings.TrimPrefix(a.v, "0") == strings.TrimPrefix(b.v, "0")
		})
		if !same {
			t.Errorf("%s = %v, want %v", row[0], got, want)
		}
	}
}

// A browser does not use these. The ones that a space would make valid are here too.
func TestDeclarationsABrowserDrops(t *testing.T) {
	for _, src := range []string{
		"margin:0px-5px", "margin:10px5px", "margin:1.px", "margin:+-5px", "margin:0--5px",
		"margin:infpx", "margin:0x10px", "margin:1_0px", "margin:0+calc(5px)", "background:rgb(1 2 3)+calc(5px)", `margin:0"5px"`, `margin:\35px`,
		"padding:-1px", "padding:5px-2px", "padding:0-2px", "padding-top:-1e999px",
		"width:-1px", "max-height:-0.1em",
		"gap:-5px", "gap:0-5px", "translate:5 5px", "font-size:-1px",
		"font-style:oblique 5", "font-style:italic bold", "font-style:oblique 5px",
		"order:1.5", "order:1e3", "order:1px", "order:calc(1px)",
		"contain-intrinsic-size:10%", "contain-intrinsic-height:-1px",
		"background:red#fff", "background:red #fff",
		"transform:scale(1.)", "transform:scale(1_0)", "transform:scale(0x1)", "transform:scale(1px)", "transform:scale(1 1)", "transform:scale(1,1,1)", "transform:scale(1,)", "transform:scale()",
		"transform:rotate(1)", "transform:rotate(1px)", "transform:translate(1)", "transform:translateZ(1%)", "transform:matrix(1,0,0,1,0)", "transform:matrix(1,0,0,1,0px,0)", "transform:perspective(-1px)", "transform:blur(1px)", "transform:scale(1),scale(1)",
		"scale:1px", "scale:1.", "opacity:1px", "opacity:calc(1px + 50%)", "opacity:calc(1 + 50%)", "zoom:-1", "zoom:reset",
		"filter:opacity(-1)", "filter:opacity(1px)", "filter:blur(1%)", "filter:blur(-1px)", "filter:drop-shadow(1px)", "filter:drop-shadow(1px red 1px)", "filter:scale(1)", "filter:alpha(opacity=50)", "filter:progid:DXImageTransform.Microsoft.Alpha(opacity=100)",
		"background:auto", "background:/", "background://", "background:0//", "background:white/50%", "background:0/ white", "background:/1px white", "background:0/1px/1px white", "background:0/1px 2px 3px white", "background:0/-1px white", "background:0/cover auto white", "background:repeat/1px white", "background:0 repeat/1px white",
		"background:0 white 0", "background:0 0 0 white", "background:left right white", "background:0 left white", "background:top 0 white", "background:left 1px 2px white", "background:left 1px right 1px white", "background:center 1px left white", "background:1px left 2px white",
		"background:repeat-x repeat white", "background:repeat repeat repeat white", "background:scroll fixed white", "background:none none white", "background:url(a) none white", "background:border-box padding-box text white", "background:margin-box white", "background:text text white", "background:white/1px 0", "background:image(a) white", "background:image-set(5) white", "background:-ms-linear-gradient(red,blue)", "background:element(#a)",
		`background:image-set(image-set("a" 1x) 1x) white`, `background:-webkit-image-set(image-set("a" 1x) 1x) white`, "background:image-set(url(a) 1x,) white", "background:image-set(none 1x) white",
		`background:url("a" b) white`, `background:url("a" "b") white`, "background:url(a b) white", "background-color:rgb(0 0 0]", "background-color:rgb(0 0 0,", "background-color:rgb(", "background-color:rgb(0 0 0 !important", "background-color:rgb(1,2,[3)", `background-color:rgb(1,2,"3)`, "color:lab([1] 2 3)", "background-image:linear-gradient(", "background:linear-gradient( ) white",
		"height:-moz-calc(50px)", "max-width:-MOZ-CALC(150px)", "font-size:-moz-calc(16px)", "font:-moz-calc(16px) a", "margin-left:-moz-calc(1px)", "opacity:-moz-calc(1)", "height:(50px)", "height:(50px", "opacity:(1", "transform:scale((1))", "box-sizing:padding-box",
		"background-color:\"\n\"", "background:url(\"a\n\") white", "background-color:\uFFFD",
		"background:light-dark(url(a)) white", "background:light-dark(url(a),url(b),url(c)) white", "background:light-dark(url(a),url(b)) url(c) white", "background:light-dark(url(a) 1x,url(b)) white", "background:light-dark(white,url(b))", "background:light-dark(red,blue) white",
		"background-image:light-dark(red,blue)", "background-color:light-dark(url(a),url(b))", "background-color:light-dark(red)", "background-color:light-dark(red,)", "background-color:light-dark(red 1,red)", "background-color:light-dark(red,inherit)", "background-color:light-dark(light-dark(red,url(a)),red)",
		"background:white,0 0", "background:0,,white", "background:white,", "background:white white",
		"color:color()", "color:color(srgb 1 1)", "color:color(srgb 1 1 1 1)", "color:color(srgb 1,1,1)", "color:color(srgb 1px 1 1)", "color:color(--a 1 1 1)", "color:color(srgb 1 1 1/)",
		"width:calc(1px + 1)", "width:min(0px, 5)", "width:calc(0)", "width:none", "max-width:auto",
		"clip:rect(0 0 0)", "clip:rect(0,0 0 0)", "clip:rect(0 0 0 1%)", "clip:rect(0 0 0 0 0)",
		"clip-path:inset()", "clip-path:inset(1)", "clip-path:inset(0 0 0 0 0)", "clip-path:inset(0) inset(0)", "clip-path:inset(0 round)", "clip-path:circle(-1px)", "clip-path:circle(at)", "clip-path:ellipse(1px)", "clip-path:polygon(0 0 1px 1px)", "clip-path:polygon(evenodd)", "clip-path:polygon(round, 0 0)", "clip-path:polygon(round 1%, 0 0)", "clip-path:polygon(round -1px, 0 0)", "clip-path:polygon(round 1px evenodd, 0 0)", "clip-path:path(1)", "clip-path:rect(0 0 0)", "clip-path:xywh(0 0 -1px 1px)", "clip-path:text",
	} {
		if got := parseDecls(stripComments(src), nil); len(got) != 0 {
			t.Errorf("%s = %v, want nothing", src, got)
		}
	}
	for _, src := range []string{
		"padding:calc(-1px)", "height:calc(1px - 2px)", "height:1e999px", "margin:-1e999px",
		"order:2", "order:-1", "order:calc(1 + 1)", "order:99999999999999",
		"font-style:oblique", "font-style:oblique 10deg", "font-style:oblique calc(10deg)",
		"contain-intrinsic-size:auto 10px", "gap:0", "gap:-0px",
		"transform:scale(1)", "transform:scale(1e0,.5)", "transform:scale(50%)", "transform:rotate(0)", "transform:rotate(1turn)rotateX(1deg)", "transform:translate(1px,2%)", "transform:translate3d(0,0,1px)", "transform:matrix(1,0,0,1,0,0)", "transform:perspective(none)", "transform:skew(1deg)", "transform:none",
		"scale:1", "scale:50% 2", "scale:1e999%", "opacity:50%", "opacity:calc(20% + 30%)", "opacity:calc(1 / 2)", "zoom:1.5", "zoom:normal",
		"filter:opacity()", "filter:opacity(.5)blur(0)", "filter:alpha(opacity=0)", "filter:progid:DXImageTransform.Microsoft.Alpha(opacity=0)", "filter:url(#a)", "filter:drop-shadow(1px 1px)", "filter:drop-shadow(red 1px 1px 2px)", "filter:hue-rotate(1deg)",
		"background:0", "background:none", "background:white none", "background:white 0/50%", "background:0 0/cover white", "background:left 1px top 1px/50% 1px url(a) white fixed", "background:center/auto auto white", "background:top left white", "background:0 center white", "background:left 1px white", "background:top 1px left white", "background:center left 1px white",
		"background:repeat-x white", "background:round space white", "background:border-box white padding-box", "background:text white", "background:0 0,white", "background:none,url(a) currentcolor", "background:url(a),url(b)", "background:image(red)", `background:image-set("a" 1x, url(b) 2x)`,
		"background:light-dark(url(a),url(b)) white", "background:light-dark( none , url(b) )", "background:light-dark(light-dark(url(a),none),linear-gradient(red,blue)) white", `background:image-set(light-dark(image-set("a" 1x),url(b)) 1x) white`,
		"background-image:url(a),light-dark(none,none)",
		// What is still open where a style ends is closed there.
		"background:url(a", `background:url("a`, `background:url("a\`, `background:url(a\`, "background:light-dark(none,none", `background:image-set("a" 1x`, `background:image-set(light-dark(url(a),url("a`,
		"color:rgb(255,255,255", "color:rgb(255,255,calc(1", "color:rgb(255,255,255 /* a", "transform:scale(0", "clip-path:inset(0", "clip:rect(0 0 0 0", "filter:opacity(0", "width:calc(1px + (2px",
		// Any character can stand in an address.
		`background:url(a\.png) white`, `background:url(a\)b) white`, `background:url(a\20 b) white`, `background:url(a\0) white`, `background:url("a\"b") white`, "background:url(\uFFFD) white", "background:url(\"\uFFFD\") white", "background-color:light-dark( red , #fff )", "background-color:light-dark(currentcolor,light-dark(red,blue))", "color:light-dark(canvas,transparent)", "background:-moz-linear-gradient(red,blue)", "background:linear-gradient(red,blue)repeat-x",
		"color:color(srgb 1 1 1)", "color:color(xyz 1% none 1/50%)", "color:color(from red srgb r g b)",
		"width:calc(1px + 1%)", "width:calc(1px * 2)", "width:auto", "max-width:none",
		"clip:rect(0,0,0,0)", "clip:rect(0 0 0 0)", "clip:rect(1px+2px auto 0)", "clip:auto",
		"clip-path:inset(0)", "clip-path:inset(1px 2% round 3px / 4px)", "clip-path:border-box inset(0)", "clip-path:circle()", "clip-path:circle(5px at left 1px)", "clip-path:ellipse(1px closest-side)", "clip-path:polygon(evenodd, 0 0, 1px 1px)", "clip-path:polygon(round 1px, 0 0)", "clip-path:polygon(evenodd round 0, 0 0)", `clip-path:path("M0,0 L1,1")`, "clip-path:rect(0 auto 0 0)", "clip-path:xywh(0 0 1px 1px)", "clip-path:url(#a)",
	} {
		if len(parseDecls(stripComments(src), nil)) == 0 {
			t.Errorf("%s = nothing, want it read", src)
		}
	}
}

func TestDisplayWords(t *testing.T) {
	for src, want := range map[string]bool{
		"block": true, "table-column": true, "inline flow-root": true, "flex block": true, "list-item block flow": true, "ruby": true,
		"run-in": false, "block inline": false, "inline-block flow": false, "none block": false, "table list-item": false, "flex grid": false, "": false,
	} {
		if validDisplay(cssWords(src, "")) != want {
			t.Errorf("validDisplay(%q) = %v", src, !want)
		}
	}
}

func TestColoursABrowserReads(t *testing.T) {
	for _, src := range []string{
		"rgb(1,2,3)", "rgb( 1 , 2 , 3 )", "rgb(1%,2%,3%)", "rgb(1,2,3,.5)", "rgba(1,2,3,50%)", "rgb(1 2 3)", "rgb(1+2+3)",
		"rgb(1% 2 3)", "rgb(none 1 2)", "rgb(1 2 3/.5)", "rgb(1 2 3 / none)", "rgb(1e999 0 0)",
		"hsl(1,2%,3%)", "hsl(1deg,2%,3%,.5)", "hsl(1 2 3)", "hsl(1 2% 3)", "hsl(none 2% 3%/50%)",
	} {
		if _, kind := parseColour(src); kind != colourValue {
			t.Errorf("%s is not read", src)
		}
	}
	for _, src := range []string{
		"rgb(1 2 3 .5)", "rgb(1,2,3/.5)", "rgb(1,2 3)", "rgb(1 2,3)", "rgb(1,2,3,)", "rgb(,1,2,3)", "rgb(1,,2 3)", "rgb(1 2 3/)",
		"rgb(1 2/3)", "rgb(1 2 3//4)", "rgb(1 2 3/4 5)", "rgb(1%,2,3)", "rgb(none,1,2)", "rgb(1,2,3,none)", "rgb(1,2)", "rgb(1,2,3,4,5)",
		"rgb()", "rgb(1px 2 3)", "hsl(1,2,3)", "hsl(1,2%,3)", "hsl(1 2% 3% .5)", "hsl(none,2%,3%)", "hsl(1% 2% 3%)",
	} {
		if _, kind := parseColour(src); kind != colourBad {
			t.Errorf("%s is read", src)
		}
	}
}

func TestLengthsStayFinite(t *testing.T) {
	ctx := lenCtx{16, 100, 16, nil}
	for src, want := range map[string]float64{
		"1e999px":                                      mostNumber,
		"-1e999px":                                     -mostNumber,
		"3e38in":                                       mostNumber,
		"-3e38in":                                      -mostNumber,
		"calc(3e38px + 3e38px)":                        mostNumber,
		"calc(3e38in*1e300)":                           mostNumber,
		"calc(1e999px - 1e999px)":                      0,
		"max(1e999px,-1e999px)":                        mostNumber,
		"calc(3e38in - 3e38in)":                        0,
		"clamp(-1e999px,10px,1e999px)":                 10,
		"calc(1e999px*0)":                              0,
		"calc(10px + 1e999px - 1e999px)":               0,
		"calc(10px + 1e10px - 1e10px)":                 10,
		"calc((1px + 2px)*3 + 1e-999px)":               9,
		"min(5px,1" + strings.Repeat("0", 400) + "px)": 5,
	} {
		if l, ok := evalLength(src, ctx); !ok || math.Abs(l.v-want) > 1e-6*math.Abs(want) {
			t.Errorf("evalLength(%.40s) = %v, %v; want %v", src, l.v, ok, want)
		}
	}
	if v, ok := angle("1e999turn"); v != 0 || !ok {
		t.Errorf("angle = %v, %v; want no turn", v, ok)
	}
}

func TestHTMLReadsValuesWithoutSpaces(t *testing.T) {
	const box = "position:relative;overflow:hidden;width:200px;height:40px"
	for _, row := range []struct{ name, src, want string }{
		{"a margin that moves text out", `<div style="overflow:hidden"><p style="margin:0 0 0-9999px;width:100px">two</p></div>one`, "one"},
		{"a margin that moves text a little", `<div style="margin:0 0 0-4px">one</div>`, "one"},
		{"two moves", `<p style="transform:scale(1)translateX(-9999px)">two</p>one`, "one"},
		{"two small moves", `<p style="transform:translateX(10px)scale(1)">one</p>`, "one"},
		{"a scale of nothing", `<p style="transform:rotate(0)scale(0)">two</p>one`, "one"},
		{"an inset", `<div style="` + box + `"><p style="position:absolute;inset:0+300px">two</p></div>one`, "one"},
		{"no height", `<div style="overflow:hidden;height:-0px">two</div>one`, "one"},
		{"no greatest height", `<div style="overflow:hidden;max-height:-0">two</div>one`, "one"},
		{"no size of letters", `<div style="font-size:-0px">two</div>one`, "one"},
		{"no size of letters in font", `<div style='font:0"Arial"'>two</div>one`, "one"},
		{"a size of letters in font", `<div style='font:14px"Arial"'>one</div>`, "one"},
		{"white after a picture", `<div style="background:url(a.png)#000"><p style="color:#fff">one</p></div>`, "one"},
		{"white after a picture for each scheme", `<p style="background:#000;background:light-dark(url(a.png),url(b.png)) #fff;color:#fff">two</p>one`, "one"},
		{"black on that white", `<p style="background:#000;background:light-dark(url(a.png),url(b.png)) #fff;color:#000">one</p>`, "one"},
		{"a picture for each scheme that a browser does not read", `<p style="background:#000;background:light-dark(url(a.png)) #fff;color:#fff">one</p>`, "one"},
		{"white letters", `<p style="color:rgb(255 255+255)">two</p>one`, "one"},
		{"white letters at the end of a style", `<p style="color:#000;color:rgb(255,255,255">two</p>one`, "one"},
		{"white letters at the end of a style element", `<style>p{color:rgb(255,255,255</style><p>two</p>one`, "one"},
		{"a style that ends in a string", `<p style='background:#000;color:#fff;background:url("a.png'>two</p>one`, "one"},
		{"an address with an escape", `<p style="background:#000;color:#fff;background:url(a\.png)">two</p>one`, "one"},
		{"a colour with a bracket in it", `<p style="color:#fff;background:#fff;background-color:rgb(1,2,[3)">two</p>one`, "one"},
		{"a height in a function of an old browser", `<div style="overflow:hidden;height:0;height:-moz-calc(50px)">two</div>one`, "one"},
		{"a height in a function that some browsers read", `<div style="overflow:hidden;height:0;height:-webkit-calc(50px)">two</div>one`, "one"},
		{"letters in a function that some browsers read", `<p style="font-size:0;font-size:-webkit-calc(16px)">two</p>one`, "one"},
		{"a width in that function and then in calc", `<div style="overflow:hidden;width:-webkit-calc(100% - 20px);width:calc(100% - 20px)">one</div>`, "one"},
		{"a width in that function in a box that shows all", `<div style="width:-webkit-calc(100% - 20px)">one</div>`, "one"},
		{"a height in brackets only", `<div style="overflow:hidden;height:0;height:(50px">two</div>one`, "one"},
		{"a height with brackets in calc", `<div style="overflow:hidden;height:0;height:calc((20px + 5px)*2">one</div>`, "one"},
		{"a colour a browser does not read", `<p style="color:#fff;color:rgb(0 0 0 1)">two</p>one`, "one"},
		{"a height below 0", `<div style="overflow:hidden;height:-1px">one</div>`, "one"},
		{"a move that is not a number", `<p style="transform:scale(1);transform:scale(0x0)">one</p>`, "one"},
		{"a last move that is not a number", `<p style="transform:scale(0);transform:scale(1.)">two</p>one`, "one"},
		{"no room between words", `<p style="word-spacing:-0px">one one</p>`, "one one"},
		{"a height without a unit it can have", `<div style="overflow:hidden;height:0px5px">one</div>`, "one"},
	} {
		text, removed := HTML(row.src)
		if text = strings.Join(strings.Fields(text), " "); text != row.want || removed != strings.Contains(row.src, "two") {
			t.Errorf("%s: %q, removed %v; want %q", row.name, text, removed, row.want)
		}
	}
}

func TestHTMLReadsVeryLargeNumbers(t *testing.T) {
	const words = "one two three four five six seven eight nine ten"
	for _, row := range []struct{ name, src, want string }{
		{"a margin", `<div style="overflow:hidden"><p style="margin:0 0 0 -1e999px">out</p></div>one`, "one"},
		{"a move", `<p style="transform:translateX(-1e999px)">out</p>one`, "one"},
		{"an indent", `<p style="text-indent:-1e999px;width:100px;white-space:nowrap">out</p>one`, "one"},
		{"math", `<div style="position:absolute;left:calc(1e999px*-1)">out</div>one`, "one"},
		{"a width", `<div style="max-width:1e999px">one</div>`, "one"},
		{"a height", `<div style="overflow:hidden;height:1e999px">one</div>`, "one"},
		{"many in each other", `<div style="overflow:hidden;height:80px">` + strings.Repeat(`<div style="line-height:1e999"><div style="margin-top:-1e999px">`, 6) + "out" + strings.Repeat("</div></div>", 6) + `one</div>`, "one"},
		{"a scale", `<p style="scale:1e999">out</p>one`, "one"},
		{"a scale in a transform", `<p style="transform:scale(1e999)">out</p>one`, "one"},
		{"a scale one way", `<p style="transform:scaleX(1e999)">out</p>one`, "one"},
		{"a padding in a box that cuts", `<p style="overflow:hidden;padding-left:1e999px">out</p>one`, "one"},
		{"a border in a box that cuts", `<p style="overflow:hidden;border-left:1e999px solid">out</p>one`, "one"},
		{"a border at the start of text from the right", `<p dir="rtl" style="overflow:hidden;border-right:1e999px solid">out</p>one`, "one"},
		{"a wide padding in a box that has a width", `<p style="overflow:hidden;width:200px;padding-left:5000px">one</p>`, "one"},
		{"a wide padding in a box as wide as its text", `<p style="overflow:hidden;float:left;padding-left:5000px">one</p>`, "one"},
		{"a wide padding in a cell as wide as its text", `<table><tr><td><div style="overflow:hidden;padding-left:5000px">one</div></td></tr></table>`, "one"},
		{"a wide padding after the text", `<p style="overflow:hidden;padding:0 5000px 0 20px">one</p>`, "one"},
		{"a child by its number", `<style>i:nth-child(n + 99999999999){display:none}</style><p><i>one</i></p>`, "one"},
		{"cells over many columns", `<table><tr><td colspan="99999999999999999999">one</td></tr></table>`, "one"},
		{"a line without a height", `<div style="overflow:hidden;height:60px"><p style="margin:0 9999px;line-height:0">order</p><p style="margin:0;width:100px">` + words + `</p></div>`,
			"one two three four five six seven eight"},
	} {
		text, _ := HTML(row.src)
		if text = strings.Join(strings.Fields(text), " "); text != row.want {
			t.Errorf("%s: %q, want %q", row.name, text, row.want)
		}
	}
}

// Browsers do not agree on the greatest length. Where a box stands after one of more than 1,000,000
// pixels, or after many that add up to more, is not known.
func TestHTMLReadsLengthsUpToAMillion(t *testing.T) {
	const box = `<div style="overflow:hidden;width:300px;height:80px;white-space:nowrap;font-size:20px">`
	span := func(style string) string { return `<span style="` + style + `"></span>` }
	for _, row := range []struct {
		name, src string
		kept      bool
	}{
		{"margins", span("margin-left:900000px") + span("margin-left:-900000px") + "one", true},
		{"larger margins", span("margin-left:1100000px") + span("margin-left:-1100000px") + "one", false},
		{"margins in em", span("margin-left:45000em") + span("margin-left:-45000em") + "one", true},
		{"larger margins in em", span("margin-left:55000em") + span("margin-left:-55000em") + "one", false},
		{"a padding", span("padding-left:900000px") + span("margin-left:-900000px") + "one", true},
		{"a larger padding", span("padding-left:1100000px") + span("margin-left:-900000px") + span("margin-left:-200000px") + "one", false},
		{"margins that add up", strings.Repeat(span("margin-left:300000px"), 4) + strings.Repeat(span("margin-left:-300000px"), 4) + "one", false},
		{"margins that add up to less", strings.Repeat(span("margin-left:200000px"), 4) + strings.Repeat(span("margin-left:-200000px"), 4) + "one", true},
		{"the width of a picture", `<img src="a.png" width="900000" height="10">` + span("margin-left:-900000px") + "one", true},
		{"a larger width of a picture", `<img src="a.png" width="1100000" height="10">` + span("margin-left:-900000px") + span("margin-left:-200000px") + "one", false},
		{"the width of a canvas", `<canvas width="900000" height="10"></canvas>` + span("margin-left:-900000px") + "one", true},
		{"a larger width of a canvas", `<canvas width="1100000" height="10"></canvas>` + span("margin-left:-900000px") + span("margin-left:-200000px") + "one", false},
		{"a height", `<div style="height:900000px"></div><div style="margin-top:-900000px"></div>one`, true},
		{"a larger height", `<div style="height:1100000px"></div><div style="margin-top:-1100000px"></div>one`, false},
		{"heights that add up", strings.Repeat(`<div style="height:300000px"></div>`, 4) + strings.Repeat(`<div style="height:1px;margin-top:-300001px"></div>`, 4) + "one", false},
		{"text at the start of a large box", `<div style="overflow:hidden;width:3000000px;height:3000000px">one</div>`, true},
		{"a box that may be large", `<div style="overflow:hidden;max-width:3000000px;max-height:3000000px">one</div>`, true},
	} {
		want := ""
		if row.kept {
			want = "one"
		}
		text, removed := HTML(box + row.src + `</div><p>two</p>`)
		if text = strings.Join(strings.Fields(text), " "); text != strings.TrimSpace(want+" two") || removed == row.kept {
			t.Errorf("%s: %q, removed %v; want %q", row.name, text, removed, want)
		}
	}
}

// A space of more than 1,000,000 pixels is not known to the pixel, but it is still a large space,
// and text that it moves out of view is left out as with a smaller one.
func TestHTMLReadsVeryLargeSpaces(t *testing.T) {
	const (
		box   = `<div style="overflow:hidden;width:300px">`
		right = `<div dir="rtl" style="overflow:hidden;width:300px">`
	)
	for _, row := range []struct {
		name, src string
		kept      bool
	}{
		{"a padding on the left", `<p style="padding-left:20px">one</p>`, true},
		{"a very large padding on the left", `<p style="padding-left:2000000px">one</p>`, false},
		{"a very large padding on the left in a box", box + `<p style="padding-left:2000000px">one</p></div>`, false},
		{"a very large padding above", `<p style="padding-top:2000000px">one</p>`, false},
		{"a very large padding below", box + `<p style="padding-bottom:2000000px">one</p></div>`, true},
		{"a very large padding on the right", box + `<p style="padding-right:2000000px">one</p></div>`, true},
		{"a padding on the right, right to left", right + `<p style="padding-right:20px">one</p></div>`, true},
		{"a very large padding on the right, right to left", right + `<p style="padding-right:2000000px">one</p></div>`, false},
		{"a margin below", box + `<p style="margin-bottom:-5px">one</p></div>`, true},
		{"a very large negative margin below", box + `<p style="margin-bottom:-2000000px">one</p></div>`, false},
		{"a very large margin below", box + `<p style="margin-bottom:2000000px">one</p></div>`, true},
		{"a margin on the right, right to left", right + `<p style="margin-right:5px">one</p></div>`, true},
		{"a very large negative margin on the right, right to left", right + `<p style="margin-right:-2000000px">one</p></div>`, false},
	} {
		want := "two"
		if row.kept {
			want = "one two"
		}
		text, removed := HTML(row.src + `<p>two</p>`)
		if text = strings.Join(strings.Fields(text), " "); text != want || removed == row.kept {
			t.Errorf("%s: %q, removed %v; want %q", row.name, text, removed, want)
		}
	}
}

// A browser reads the size of a column, and draws nothing that stands in one.
func TestHTMLLeavesOutTableColumns(t *testing.T) {
	for _, display := range []string{"table-column", "table-column-group"} {
		for _, row := range []struct {
			src   string
			shown bool
		}{
			{`<div style="display:X">two</div>`, false},
			{`<span style="display:X">two</span>`, false},
			{`<div style="display:X"><p style="display:block">two</p></div>`, false},
			{`<div style="display:table"><div style="display:X">two</div></div>`, false},
			{`<div style="display:X;float:none;position:relative">two</div>`, false},
			{`<div style="display:block"><div style="display:X"><div style="position:absolute">two</div></div></div>`, false},
			{`<div style="display:X;float:left">two</div>`, true},
			{`<div style="display:X;float:right">two</div>`, true},
			{`<div style="display:X;position:absolute">two</div>`, true},
			{`<div style="display:X;position:fixed">two</div>`, true},
			{`<div style="display:flex"><div style="display:X">two</div></div>`, true},
			{`<div style="display:inline-flex"><div style="display:X">two</div></div>`, true},
			{`<div style="display:grid"><div style="display:X">two</div></div>`, true},
			{`<div style="display:flex"><p><span style="display:X">two</span></p></div>`, false},
			{`<fieldset style="display:X">two</fieldset>`, true},
			{`<dialog open style="display:X">two</dialog>`, true},
			{`<dialog open style="display:X;position:absolute">two</dialog>`, true},
			{`<dialog open style="display:X;position:static">two</dialog>`, false},
			{`<dialog open style="display:X;position:initial">two</dialog>`, false},
			{`<dialog open style="display:X;position:inherit">two</dialog>`, false},
			{`<dialog open style="display:X;position:revert">two</dialog>`, true},
			{`<dialog open style="display:X;position:relative">two</dialog>`, false},
			{`<div style="display:none;display:X;display:block">two</div>`, true},
		} {
			src := strings.ReplaceAll(row.src, "X", display) + "<p>one</p>"
			want := "one"
			if row.shown {
				want = "two one"
			}
			text, removed := HTML(src)
			if text = strings.Join(strings.Fields(text), " "); text != want || removed == row.shown {
				t.Errorf("%s: %q, removed %v; want %q", src, text, removed, want)
			}
		}
	}
}

func TestDimension(t *testing.T) {
	for src, want := range map[string]string{
		"50": "50px", " 50": "50px", "50.": "50px", "50.5": "50.5px", "50%": "50%", "50.%": "50%", "50.5.5": "50.5px", "50px": "50px", "50 %": "50px", "0": "0px",
		"": "", ".5": "", "-5": "", "+5": "", "a": "",
	} {
		if got, ok := dimension(src); got != want || ok != (want != "") {
			t.Errorf("dimension(%q) = %q, %v; want %q", src, got, ok, want)
		}
	}
}

// TestDimensionBoundsANumber checks that a number with many digits keeps its value and not its length.
func TestDimensionBoundsANumber(t *testing.T) {
	zeros, nines := strings.Repeat("0", 2*maxValue), strings.Repeat("9", 2*maxValue)
	for _, src := range []string{zeros, zeros + "100", zeros + "100.5", "100." + zeros + "5", "0." + zeros[:200] + "5", "33." + strings.Repeat("3", 2*maxValue), nines, nines + "." + nines} {
		want, _ := readNumber(src)
		for end, unit := range map[string]string{"": "px", "px": "px", "%": "%"} {
			d, ok := dimension(src + end)
			number, found := strings.CutSuffix(d, unit)
			if got, valid := cssNumber(number); !ok || !found || !valid || got != want || len(d) > maxValue {
				t.Errorf("dimension of %d digits%s: %d bytes, %v; want %v", len(src), end, len(d), got, want)
			}
		}
	}
}

func TestNumbersInNthChild(t *testing.T) {
	for _, row := range []struct {
		src  string
		a, b int
		ok   bool
	}{
		{"n-3", 1, -3, true},
		{"2n + 1", 2, 1, true},
		{"99999999999", 0, noChild, true},
		{"99999999999n + 3", 0, 0, true},
		{"n + 99999999999", 0, 0, true},
		{"n - 99999999999", 0, 0, true},
		{"n+99999999999", 0, 0, true},
		{"n-99999999999", 0, 0, false}, // n-9 is one name, and a name takes no such number
		{"1.5", 0, 0, false},
		{"1_0", 0, 0, false},
	} {
		if a, b, ok := nth(row.src); a != row.a || b != row.b || ok != row.ok {
			t.Errorf("nth(%q) = %d, %d, %v", row.src, a, b, ok)
		}
	}
}

// A sum of lengths that are not finite is not a number, and compares as false with all others.
func TestDrawnLengthsStayFinite(t *testing.T) {
	c := computed{zoom: mostNumber}
	d := drawn{times: [2]float64{mostNumber, 1}}
	for range 20 {
		c.wide = c.zoomedBy(c.wide + mostNumber)
		d.move(0, mostNumber)
	}
	if c.wide != mostNumber || d.by[0] != mostNumber {
		t.Errorf("wide %v, by %v; want %v", c.wide, d.by[0], mostNumber)
	}
}

func TestBrowserDivergentAndInvalidValues(t *testing.T) {
	// Invalid values are dropped so the earlier valid declaration holds.
	for _, src := range []string{
		"height:fit-content()",
		"width:fit-content( )",
		"width:fit-content(-10px)",
		"text-indent:0 hanging hanging",
		"text-indent:0 each-line each-line",
		"translate:0 0 1%",
		"opacity:calc(-moz-calc(50px))",
		`opacity:calc(\-moz-calc(50px))`,
		"background-image:linear-gradient(top, red, blue)",
		"background-image:linear-gradient(to left right, red, blue)",
		"background-image:linear-gradient(foo, red, blue)",
		"background-image:linear-gradient(red, [blue])",
		`background-image:linear-gradient(red, "blue")`,
		"background-image:linear-gradient(10px, red, blue)",
		"background-image:radial-gradient(foo, red, blue)",
		"background-image:conic-gradient(from, red, blue)",
		`background-image:image-set("a.png" 1x, "b.png" 1x)`,
		`background-image:image-set("a.png" -1x)`,
		"background-image:cross-fade(x)",
		"background-image:-webkit-gradient(x)",
	} {
		if got := parseDecls(stripComments(src), nil); len(got) != 0 {
			t.Errorf("%s = %v, want dropped", src, got)
		}
	}

	// Valid earlier declarations hold when invalid ones follow.
	for _, row := range []struct {
		name, src, want string
		removed         bool
	}{
		{"invalid opacity keeps visible", `<p style="opacity:1;opacity:calc(-moz-calc(50px))">Order summary</p>`, "Order summary", false},
		{"invalid translate keeps visible", `<p style="translate:0 0;translate:0 0 1%">Order summary</p>`, "Order summary", false},
		{"invalid text-indent hanging keeps visible", `<p style="text-indent:0;text-indent:20px hanging hanging">Order summary</p>`, "Order summary", false},
		{"invalid text-indent each-line keeps visible", `<p style="text-indent:0;text-indent:20px each-line each-line">Order summary</p>`, "Order summary", false},
		{"empty fit-content keeps height zero", `<div style="overflow:hidden;height:0;height:fit-content()">details</div><p>Summary</p>`, "Summary", true},
		{"empty fit-content keeps height forty", `<div style="overflow:hidden;height:40px;height:fit-content()">Summary</div>`, "Summary", false},
		// Browser-divergent display words cannot override display:none.
		{"display ruby", `<div style="display:none;display:ruby">details</div><p>Summary</p>`, "Summary", true},
		{"display ruby-base", `<div style="display:none;display:ruby-base">details</div><p>Summary</p>`, "Summary", true},
		{"display ruby-text", `<div style="display:none;display:ruby-text">details</div><p>Summary</p>`, "Summary", true},
		{"display ruby-base-container", `<div style="display:none;display:ruby-base-container">details</div><p>Summary</p>`, "Summary", true},
		{"display ruby-text-container", `<div style="display:none;display:ruby-text-container">details</div><p>Summary</p>`, "Summary", true},
		{"display math", `<div style="display:none;display:math">details</div><p>Summary</p>`, "Summary", true},
		{"display ruby alone", `<div style="display:ruby">Summary</div>`, "Summary", false},
		// Browser-divergent size keywords cannot override height:0 / max-height:0 / width:0.
		{"height -moz-available", `<div style="overflow:hidden;height:0;height:-moz-available">details</div><p>Summary</p>`, "Summary", true},
		{"height -moz-fit-content", `<div style="overflow:hidden;height:0;height:-moz-fit-content">details</div><p>Summary</p>`, "Summary", true},
		{"height -moz-max-content", `<div style="overflow:hidden;height:0;height:-moz-max-content">details</div><p>Summary</p>`, "Summary", true},
		{"height -webkit-fill-available", `<div style="overflow:hidden;height:0;height:-webkit-fill-available">details</div><p>Summary</p>`, "Summary", true},
		{"height -webkit-fit-content", `<div style="overflow:hidden;height:0;height:-webkit-fit-content">details</div><p>Summary</p>`, "Summary", true},
		{"height -webkit-max-content", `<div style="overflow:hidden;height:0;height:-webkit-max-content">details</div><p>Summary</p>`, "Summary", true},
		{"width -webkit-min-content over zero", `<div style="overflow:hidden;width:0;width:-webkit-min-content">details</div><p>Summary</p>`, "Summary", true},
		{"height intrinsic", `<div style="overflow:hidden;height:0;height:intrinsic">details</div><p>Summary</p>`, "Summary", true},
		{"height min-intrinsic", `<div style="overflow:hidden;height:0;height:min-intrinsic">details</div><p>Summary</p>`, "Summary", true},
		{"max-height stretch", `<div style="overflow:hidden;max-height:0;max-height:stretch">details</div><p>Summary</p>`, "Summary", true},
		{"height fit-content length", `<div style="overflow:hidden;height:0;height:fit-content(40px)">details</div><p>Summary</p>`, "Summary", true},
		// -webkit-calc standalone, nested, and escaped.
		{"nested webkit-calc height", `<div style="overflow:hidden;height:0;height:calc(-webkit-calc(50px))">details</div><p>Summary</p>`, "Summary", true},
		{"nested webkit-calc max-height", `<div style="overflow:hidden;max-height:0;max-height:calc(-webkit-calc(50px))">details</div><p>Summary</p>`, "Summary", true},
		{"nested webkit-calc font-size", `<p style="font-size:0;font-size:calc(-webkit-calc(16px))">details</p><p>Summary</p>`, "Summary", true},
		{"nested webkit-calc opacity", `<p style="opacity:0;opacity:calc(-webkit-calc(1))">details</p><p>Summary</p>`, "Summary", true},
		{"escaped webkit-calc height", `<div style="overflow:hidden;height:0;height:\-webkit-calc(50px)">details</div><p>Summary</p>`, "Summary", true},
		{"escaped nested webkit-calc", `<p style="opacity:0;opacity:calc(\-webkit-calc(1))">details</p><p>Summary</p>`, "Summary", true},
		{"webkit-calc padding-top", `<div style="overflow:hidden;height:40px"><p style="padding-top:calc(-webkit-calc(50px))">details</p></div><p>Summary</p>`, "Summary", true},
		{"webkit-calc margin-left", `<div style="overflow:hidden;width:100px"><p style="margin-left:calc(-webkit-calc(-200px))">details</p></div><p>Summary</p>`, "Summary", true},
		{"webkit-calc text-indent", `<p style="text-indent:calc(-webkit-calc(-200px))">details</p><p>Summary</p>`, "Summary", true},
		{"webkit-calc background keeps fallback", `<p style="color:#fff;background:#fff;background:rgb(-webkit-calc(0),0,0)">details</p><p>Summary</p>`, "Summary", true},
		{"webkit-calc width fallback", `<div style="overflow:hidden;width:-webkit-calc(100% - 20px);width:calc(100% - 20px)">Summary</div>`, "Summary", false},
		// Trailing backslash in font shorthand.
		{"font zero trailing backslash", `<p style="font: 0 a\">details</p><p>Summary</p>`, "Summary", true},
		{"font 16px trailing backslash", `<p style="font: 16px a\">Summary</p>`, "Summary", false},
		// Extreme line-height and text-indent without overflow:hidden.
		{"extreme line-height", `<p style="line-height:99999px">details</p><p>Summary</p>`, "Summary", true},
		{"extreme text-indent pct", `<p style="text-indent:9999%">details</p><p>Summary</p>`, "Summary", true},
		// Doubtful background images/gradients check both fallback and new background.
		{"paint over white hides white text", `<div style="background:#fff;background:#000 paint(banner)"><p style="color:#fff">details</p></div><p>Summary</p>`, "Summary", true},
		{"moz gradient over white hides white text", `<div style="background:#fff;background:#000 -moz-linear-gradient(red,blue)"><p style="color:#fff">details</p></div><p>Summary</p>`, "Summary", true},
		{"image() over white hides white text", `<div style="background:#fff;background:#000 image(navy)"><p style="color:#fff">details</p></div><p>Summary</p>`, "Summary", true},
		{"cross-fade over white hides white text", `<div style="background:#fff;background:#000 cross-fade(url(a.png),url(b.png))"><p style="color:#fff">details</p></div><p>Summary</p>`, "Summary", true},
		{"image-set over white hides white text", `<div style="background:#fff;background:#000 image-set(url(a.png) 1x,url(b.png) 2x)"><p style="color:#fff">details</p></div><p>Summary</p>`, "Summary", true},
		{"webkit-gradient over white hides white text", `<div style="background:#fff;background:#000 -webkit-gradient(linear,0 0,0 100%,from(red),to(blue))"><p style="color:#fff">details</p></div><p>Summary</p>`, "Summary", true},
		{"paint over dark keeps white text", `<div style="background:#000;background:#111 paint(banner)"><p style="color:#fff">Summary</p></div>`, "Summary", false},
		{"valid gradient over contrasting fallback", `<div style="background:#000;background-image:linear-gradient(#111,#333)"><p style="color:#fff">Summary</p></div>`, "Summary", false},
	} {
		text, removed := HTML(row.src)
		if text = strings.Join(strings.Fields(text), " "); text != row.want || removed != row.removed {
			t.Errorf("%s: got (%q, removed=%v), want (%q, removed=%v)", row.name, text, removed, row.want, row.removed)
		}
	}
}

// TestParseDeclsBoundsASize checks that a size is kept only up to maxValue, and that a longer one
// counts as a value that is not known here.
func TestParseDeclsBoundsASize(t *testing.T) {
	sum := func(most int) string {
		v := "calc(1px"
		for len(v)+len(" + 1px)") <= most {
			v += " + 1px"
		}
		return v + ")"
	}
	short, long := sum(maxValue), sum(2*maxValue)
	for _, name := range []string{
		"width", "height", "max-width", "margin-left", "padding", "gap", "left", "font-size", "line-height", "grid-template-columns", "grid-auto-rows",
	} {
		if got := parseDecls(name+":"+short, nil); slices.ContainsFunc(got, func(d decl) bool { return d.v == notRead }) || len(got) == 0 {
			t.Errorf("%s of %d bytes: got %d declarations, want it to be read", name, len(short), len(got))
		}
		for _, end := range []string{"", " !important"} {
			got := parseDecls(name+":"+long+end, nil)
			if !slices.ContainsFunc(got, func(d decl) bool { return d.v == notRead }) {
				t.Errorf("%s of %d bytes%s: not noted", name, len(long), end)
			}
			for _, d := range got {
				if len(d.v) > maxValue || d.p < nProps && d.important != (end != "") {
					t.Errorf("%s of %d bytes%s: got a value of %d bytes, important %v", name, len(long), end, len(d.v), d.important)
				}
			}
		}
	}
	// What is not valid is dropped at any length, so the earlier one holds.
	for _, name := range []string{"width", "height", "margin-left", "left", "font-size", "line-height"} {
		if got, want := parseDecls(name+":5px;"+name+":"+long+" red", nil), parseDecls(name+":5px", nil); !slices.Equal(got, want) {
			t.Errorf("%s with a long value that is not valid: got %v, want %v", name, got, want)
		}
	}
}

func TestHTMLWarnsOfASizeItDoesNotWorkOut(t *testing.T) {
	long := "calc(300px" + strings.Repeat(" + 1px", maxValue/6) + ")"
	for _, c := range []struct {
		name, src string
		removed   bool
	}{
		{"style attribute", `<p style="width:` + long + `">Your order has shipped</p>`, true},
		{"style sheet", `<style>p{width:` + long + `}</style><p>Your order has shipped</p>`, true},
		{"picture", `<p style="background-image:url(data:image/png;base64,` + strings.Repeat("A", 2*maxValue) + `)">Your order has shipped</p>`, false},
		{"fonts of a usual length", `<p style="width:300px;font-family:` + strings.Repeat("Arial,", 20) + `sans-serif">Your order has shipped</p>`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, removed := HTML(c.src); removed != c.removed {
				t.Errorf("removed = %v, want %v", removed, c.removed)
			}
		})
	}
}
