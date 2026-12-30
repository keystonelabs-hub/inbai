// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
)

// In each message, a box that a style adds, or a form field, pushes "Lunch" out of a box that
// cuts off its text.
func TestHTMLNotesTextThatAnAddedBoxPushesOut(t *testing.T) {
	for _, tt := range []struct{ name, src string }{
		{"an indent in the box", `<style>p::before{content:"x";display:inline-block;text-indent:400px}</style>` + cutBox + `width:300px;white-space:nowrap"><p>Lunch</p></div>`},
		{"a space in the mark of a quote", `<style>q::before{padding-left:400px}</style>` + cutBox + `width:300px;white-space:nowrap"><q>Lunch</q></div>`},
		{"letters made larger", `<style>p::before{content:"MM";font-size-adjust:20}</style>` + cutBox + `width:300px;white-space:nowrap"><p>Lunch</p></div>`},
		{"a size from flex", `<style>p{display:flex}p::before{content:"";flex:1 0 400px}</style>` + cutBox + `width:300px;white-space:nowrap"><p>Lunch</p></div>`},
		{"a high size from flex", `<style>p{display:flex;flex-direction:column;margin:0}p::before{content:"";flex:0 0 60px}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`},
		{"a box above the text of a turned column", `<style>div div{display:flex;flex-direction:column-reverse}div div::after{content:"";flex:0 0 24px}</style>` + cutBox + `width:300px;height:64px"><div>See you</div><div>Lunch</div></div>`},
		{"a part of the width of a row", `<style>div div{display:inline-flex}div div::before{content:"";width:50%}</style>` + cutBox + `width:300px;height:20px"><div>See you there Lunch</div></div>`},
		{"a wide form field in a cell", cutBox + `width:300px"><table><tr><td nowrap><textarea cols="90" rows="1"></textarea> Lunch</td></tr></table></div>`},
		{"a moving line in a cell", cutBox + `width:300px"><table><tr><td><marquee width="400">news</marquee></td><td>Lunch</td></tr></table></div>`},
		{"a line that moves without a width", cutBox + `width:300px;white-space:nowrap"><marquee></marquee> Lunch</div>`},
		{"a part at the right of centred words", `<style>.g::before{content:"";float:right;width:200px;height:20px}</style>` + cutBox + `width:300px"><div class="g" style="text-align:center;margin-left:-200px">Lunch</div></div>`},
		{"a line that moves with a margin", cutBox + `width:300px;white-space:nowrap"><marquee style="width:10%;margin-right:100%">x</marquee> Lunch</div>`},
		{"a line that moves beside a float", cutBox + `width:300px;height:20px"><div style="float:left">See </div><marquee></marquee> Lunch</div>`},
		{"a high box with a shape", `<style>p{margin:0}p::before{content:"";display:block;width:100%;aspect-ratio:3}</style>` + cutBox + `width:300px;height:100px"><p>Lunch</p></div>`},
		{"a high box with a shape and a width", `<style>p{margin:0}p::before{content:"";display:block;width:200px;aspect-ratio:auto 2/1}</style>` + cutBox + `width:300px;height:100px"><p>Lunch</p></div>`},
		{"a box that floats", `<style>p::before{content:"x";display:block;float:left;width:300px}</style>` + cutBox + `width:300px;white-space:nowrap"><p>Lunch</p></div>`},
		{"a space in an older column", `<style>p{display:-webkit-box;-webkit-box-orient:vertical}p::before{content:"";padding-left:300px}</style>` + cutBox + `width:300px;white-space:nowrap"><p>Lunch</p></div>`},
		{"a word that is wider than its place in a row", `<style>p{display:flex}p::before{content:"MMMMMMMMMM";flex:0 0 1px}</style>` + cutBox + `width:140px;white-space:nowrap"><p>Lunch</p></div>`},
		{"a part of a height", `<style>p{height:80px;margin:0}p::before{content:"";display:block;height:100%}</style>` + cutBox + `width:300px;height:80px"><p>Lunch</p></div>`},
		{"a field beside the text of a row", `<style>p{display:flex}p::before{content:"";width:320px;flex:none}</style>` + cutBox + `width:300px;white-space:nowrap"><p>Lunch</p></div>`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, removed := HTML(tt.src); !removed {
				t.Errorf("got %q, without the note", got)
			}
		})
	}
}

// A box that a style adds floats, and does not move "Lunch" back into the box that cuts it off.
func TestHTMLNotesTextBesideAnAddedBoxThatFloats(t *testing.T) {
	for _, tt := range []struct{ name, added string }{
		{"at the right", `content:"x";float:right;width:200px`},
		{"at the end", `content:"x";float:inline-end;width:120px`},
		{"without a height", `content:"x";float:left;width:200px;height:0`},
		{"with nothing in it", `content:"";float:left;width:200px`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := `<style>.a::before{` + tt.added + `}</style>` + cutBox + `width:300px"><div class="a" style="margin-left:-200px">Lunch</div></div>`
			if got, removed := HTML(src); !removed {
				t.Errorf("got %q, without the note", got)
			}
		})
	}
}

// The added box has the first column, so "Lunch" is in the second one, past the end of the box.
func TestHTMLNotesTextInAColumnPastTheBox(t *testing.T) {
	for _, columns := range []string{
		"grid-template-columns:400px auto",
		"grid-template-columns:minmax(300px,1fr) 1fr",
		"grid-template-columns:repeat(2,300px)",
		"grid-template-columns:[a] 400px [b] auto",
		"grid-template-columns:290px 1fr;gap:20px",
		"grid-template:auto / 400px auto",
		"grid-template-columns:20px 1fr;grid-template:auto / 400px auto",
		"grid-auto-flow:column;grid-auto-columns:400px",
		"grid-auto-flow:column;grid-template-columns:400px",
	} {
		t.Run(columns, func(t *testing.T) {
			src := `<style>p{display:grid;` + columns + `}p::before{content:""}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`
			if got, removed := HTML(src); !removed {
				t.Errorf("got %q, without the note", got)
			}
		})
	}
}

// The words start where the column of the added box ends, and it can be narrower than the box.
func TestHTMLNotesTextToTheLeftOfAnAddedBoxInAGrid(t *testing.T) {
	const words = "Dinner is off today"
	for _, tt := range []struct{ name, sign, box, grid, words string }{
		{"a wide box", `content:"";width:200px`, "width:300px", "grid-template-columns:0 1fr;margin-left:-200px", words},
		{"a box with a height", `content:"";width:200px;height:20px`, "width:300px", "grid-template-columns:20px 1fr;margin-left:-150px", words},
		{"a long sign", `content:"Our new offer of the week"`, "width:600px", "grid-template-columns:10px 10px 1fr;margin-left:-250px", words},
		{"large letters", `content:"xx";font-size:150px`, "width:300px;height:60px", "grid-template-columns:5% 1fr;margin-left:-200px", words},
		{"a margin", `content:"x";margin-right:200px`, "width:300px", "grid-template-columns:repeat(2,20px 1fr);margin-left:-150px", words},
		{"a small sign", `content:"";width:40px;height:20px`, "width:300px", "grid-template-columns:0 1fr;margin-left:-40px", "It is off"},
		{"words in a box", `content:"";width:200px;height:20px`, "width:300px", "grid-template-columns:0 1fr;margin-left:-200px", "<span>" + words + "</span>"},
		{"more lines than fit", `content:"";width:100px;height:10px`, "width:300px;height:40px", "grid-template-columns:0 1fr;gap:20px", strings.Repeat(words+" ", 5)},
		{"a sign with a place", `content:"x";grid-column:1/-1`, "width:300px;height:20px", "grid-template-columns:1fr 1fr", words},
		{"a sign in the first column", `content:"";margin-right:295px;grid-column:1`, "width:300px", "grid-template-columns:auto auto;gap:8px", "Lunch"},
		{"words as high as the sign beside them", `content:"";grid-column:1;height:60px`, "width:300px", "grid-template-columns:1fr 1fr;margin-top:-60px", words},
		{"words as high as a sign in the first row", `content:"x";grid-row:1;height:60px`, "width:300px", "grid-template-columns:1fr 1fr;margin-top:-60px", words},
		{"words as high as a sign over two columns", `content:"";grid-column:1/3;height:60px`, "width:300px", "grid-template-columns:1fr 1fr 1fr;margin-top:-60px", words},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := `<style>p{margin:0;display:grid;` + tt.grid + `}p::before{` + tt.sign + `}</style><div style="font:16px/20px Arial;overflow:hidden;` + tt.box + `"><p>` + tt.words + `</p></div>`
			if got, removed := HTML(src); !removed {
				t.Errorf("got %q, without the note", got)
			}
		})
	}
}

func TestHTMLKeepsTextBesideAnAddedBox(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"a sign at the right of centred words", `<style>p{text-align:center}p::before{content:"x";float:right}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a wide box at the right", `<style>p::before{content:"";float:right;width:200px;height:20px}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a sign in a column of its own", `<style>p{display:grid;grid-template-columns:auto 1fr;gap:8px}p::before{content:"x"}</style>` + cutBox + `width:300px"><p>Lunch</p></div>`, "Lunch"},
		{"a sign in a column with a width", `<style>p{display:grid;grid-template-columns:20px 1fr}p::before{content:"x"}</style><p>Lunch</p>`, "Lunch"},
		{"a wide box in a column of its own", `<style>p{margin:0;display:grid;grid-template-columns:auto 1fr;gap:8px}p::before{content:"";width:100px;height:20px}</style>` + cutBox + `width:300px"><p>See you at lunch</p></div>`, "See you at lunch"},
		{"a sign that names its column", `<style>p{margin:0;display:grid;grid-template-columns:20px 1fr}p::before{content:"x";grid-column:1}</style>` + cutBox + `width:300px"><p>See you at lunch</p></div>`, "See you at lunch"},
		{"a sign in the first column of a low line", `<style>p{margin:0;display:grid;grid-template-columns:auto 1fr;gap:0 8px}p::before{content:"•";grid-column:1}</style>` + cutBox + `width:300px;height:20px"><p>See you at lunch</p></div>`, "See you at lunch"},
		{"a sign in the first row of a low line", `<style>p{margin:0;display:grid;grid-template-columns:20px 1fr;gap:8px;overflow:hidden;height:20px}p::before{content:"›";grid-row:1}</style><div style="font:16px/20px Arial"><p>See you at lunch</p></div>`, "See you at lunch"},
		{"a sign in the first cell of a low line", `<style>p{margin:0;display:grid;grid-template-columns:auto 1fr;gap:0 8px}p::before{content:"•";grid-area:1 / 1}</style>` + cutBox + `width:300px;height:20px"><p>See you at lunch</p></div>`, "See you at lunch"},
		{"a sign in a column after each item", `<style>ul{margin:0;padding:0;list-style:none}li{display:grid;grid-template-columns:1fr auto;gap:8px}li::after{content:"›"}</style>` + cutBox + `width:300px"><ul><li>Lunch</li><li>Dinner</li></ul></div>`, "Lunch\nDinner"},
		{"a sign in a column before each item of a low list", `<style>ul{margin:0;padding:0;list-style:none}li{display:grid;grid-template-columns:auto 1fr;gap:8px}li::before{content:"•"}</style>` + cutBox + `width:300px;height:48px"><ul><li>Lunch</li><li>Dinner</li></ul></div>`, "Lunch\nDinner"},
		{"a part beside a sign in a low grid", `<style>p{display:grid;grid-template-columns:1fr 1fr;gap:8px;margin:0}p::before{content:"";width:60px;height:60px}</style><div style="overflow:hidden;width:300px;height:90px;font:14px/20px Arial"><p><span>See you</span></p><div>Lunch</div></div>`, "See you\n\nLunch"},
		{"a sign at the right of words that go to the left", `<style>p{direction:rtl}p::before{content:"x";float:right}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a sign at the end of words that go to the left", `<style>p{direction:rtl}p::before{content:"x";float:inline-end}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a small sign", `<style>p::before{content:"x";text-indent:4px;display:inline-block}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"the marks of a quote", cutBox + `width:300px;height:60px"><q>Lunch</q></div>`, "Lunch"},
		{"a small size from flex", `<style>p{display:flex}p::before{content:"";flex:0 0 20px}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a small box in the parts of a row", `<style>p{display:flex;margin:0}span::before{content:"";width:1em;height:20px;display:block}</style>` + cutBox + `width:300px;height:60px"><p><span>See you</span><span>Lunch</span></p></div>`, "See you Lunch"},
		{"a sign after each part of a row", `<style>p{display:flex;margin:0}span::after{content:" |"}</style>` + cutBox + `width:300px;height:20px"><p><span>See you</span><span>Lunch</span></p></div>`, "See you Lunch"},
		{"a low box with a shape", `<style>p{margin:0}p::before{content:"";display:block;width:100px;aspect-ratio:5}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a small box that floats", `<style>p::before{content:"";display:block;float:left;width:20px;height:20px}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a part of no height", `<style>p{margin:0}p::before{content:"";display:inline-block;height:100%;vertical-align:middle}</style>` + cutBox + `width:300px;height:60px"><p>Lunch</p></div>`, "Lunch"},
		{"a line below a heading", `<style>h2::after{content:"";display:block;height:2px;width:40px}h2{margin:0}</style>` + cutBox + `width:300px;height:60px"><h2>See you</h2>Lunch</div>`, "See you\n\nLunch"},
		{"cells with room at the sides", `<div style="overflow:hidden;width:480px;font:14px Arial"><table width="100%" cellpadding="10" cellspacing="0"><tr><td>Lunch</td><td align="right" style="padding:10px 20px"><div>tomorrow evening</div></td></tr></table></div>`, "Lunch\ntomorrow evening"},
		{"a cell with a part of the width", `<div style="overflow:hidden;width:480px;font:14px Arial"><table width="100%" cellpadding="8"><tr><td width="30%">Dinner</td><td align="right"><div>Lunch</div></td></tr></table></div>`, "Dinner\nLunch"},
		{"a field in a cell", cutBox + `width:300px"><table><tr><td><input size="10"></td><td>Lunch</td></tr></table></div>`, "Lunch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, removed := HTML(tt.src)
			if removed || got != tt.want {
				t.Errorf("got %q, removed %v, want %q", got, removed, tt.want)
			}
		})
	}
}

// The words go to the left on one line, and the added box leaves no room for them.
func TestHTMLNotesTextToTheLeftOfAWideAddedBox(t *testing.T) {
	src := `<style>p{direction:rtl;white-space:nowrap}p::before{content:"x";float:inline-start;width:200px}</style>` + cutBox + `width:200px;height:48px"><p>Lunch</p></div>`
	if got, removed := HTML(src); !removed {
		t.Errorf("got %q, without the note", got)
	}
}
