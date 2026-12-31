// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The texts of the cards below.
const (
	orderEN = "Thank you for your order. We have packed every item with care and the parcel will leave our " +
		"warehouse tomorrow morning. You can follow it with the link below, and our support team is glad to " +
		"help if anything is missing when it arrives."
	orderMore = " If you would like to change the delivery address, please answer this mail before six this " +
		"evening. We wish you a pleasant day and hope to see you again soon."
	orderMarked = "Thank you for your order. We have packed every item with care and the <b>parcel will leave</b> " +
		`our warehouse <span style="color:#b00">tomorrow morning.</span> You can follow it with the link below, ` +
		"and our support team is glad to help if anything is missing when it arrives."
	orderDE = "Vielen Dank für Ihre Bestellung. Wir haben alle Artikel sorgfältig geprüft und das Paket verlässt " +
		"morgen früh unser Lager. Über den Link können Sie die Sendung verfolgen, und bei Fragen hilft Ihnen " +
		"unser Kundendienst gern weiter."
	orderDA = "Tak for din ordre. Vi har pakket alle varer omhyggeligt, og pakken forlader vores lager i morgen " +
		"tidlig. Du kan følge den på linket herunder, og vores kundeservice hjælper gerne, hvis noget mangler " +
		"ved leveringen."
	orderShort = "Your parcel is on its way and should arrive on Thursday before noon."
	orderRU    = "Спасибо за ваш заказ. Мы бережно упаковали все товары, и посылка покинет наш склад завтра утром. " +
		"Следить за ней можно по ссылке ниже, а наша служба поддержки с радостью поможет, если чего-то не хватает."
	orderEL = "Σας ευχαριστούμε για την παραγγελία σας. Συσκευάσαμε όλα τα προϊόντα με προσοχή και το δέμα θα " +
		"φύγει από την αποθήκη μας αύριο το πρωί. Μπορείτε να το παρακολουθήσετε με τον παρακάτω σύνδεσμο."
	orderPL = "Dziękujemy za zamówienie. Starannie zapakowaliśmy wszystkie produkty, a paczka opuści nasz magazyn " +
		"jutro rano. Możesz ją śledzić pod poniższym linkiem, a nasz zespół chętnie pomoże, jeśli czegoś zabraknie."
	orderCS = "Děkujeme za vaši objednávku. Všechno zboží jsme pečlivě zabalili a balík opustí náš sklad zítra " +
		"ráno. Zásilku můžete sledovat na odkazu níže a náš tým vám rád pomůže, kdyby něco chybělo."
	orderTR = "Siparişiniz için teşekkür ederiz. Tüm ürünleri özenle paketledik ve koliniz yarın sabah depomuzdan " +
		"çıkacak. Aşağıdaki bağlantıdan takip edebilirsiniz, eksik bir şey olursa ekibimiz size yardımcı olur."
)

// What the text of a card is in: TEXT is where it goes.
const (
	inP     = `<p style="margin:0">TEXT</p>`
	inBold  = `<p style="margin:0"><b>TEXT</b></p>`
	inSmall = `<span style="font-size:12px">TEXT</span>`
	inFont  = `<font face="Verdana, Arial">TEXT</font>`
)

// logo is a picture that the text goes around.
func logo(w, h int, side string) string {
	return fmt.Sprintf(`<img src="logo.png" width="%d" height="%d" alt="" style="float:%s">`, w, h, side)
}

// cell is a table of one cell, as wide as the card.
func cell(in string) string {
	return `<table width="100%" cellpadding="0" cellspacing="0" border="0"><tr><td>` + in + `</td></tr></table>`
}

// orderCard is a box that is width wide and cuts off what is below its height, with a text in
// it. The numbers are what a browser shows of it, in each font the style can end in on the
// reader's machine: the text needs a box that is high px high in the font that takes most room.
// In a box of cut px, the first shown words are whole above the edge in each of the fonts, and
// from word number gone on a word is whole below the edge in one of them.
type orderCard struct {
	name             string
	width, high      int
	style, in, text  string
	cut, shown, gone int
}

var orderCards = []orderCard{
	{"Arial", 300, 120, "font-family:Arial,sans-serif;font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderEN, 90, 25, 35},
	{"Helvetica first", 260, 108, "font-family:Helvetica,Arial,sans-serif;font-size:13px;line-height:18px",
		logo(48, 48, "left") + inP, orderEN, 54, 19, 19},
	{"Georgia, picture on the right", 340, 132, "font-family:Georgia,serif;font-size:15px;line-height:22px",
		logo(80, 60, "right") + inP, orderEN, 99, 28, 38},
	{"Verdana", 320, 108, "font-family:Verdana,Arial,sans-serif;font-size:12px;line-height:18px",
		logo(72, 72, "left") + inP, orderEN, 45, 14, 19},
	{"Tahoma, Danish", 280, 114, "font-family:Tahoma,Arial,sans-serif;font-size:13px;line-height:19px",
		logo(56, 40, "left") + inP, orderDA, 85, 27, 33},
	{"Trebuchet MS, German", 360, 126, "font-family:'Trebuchet MS',Helvetica,sans-serif;font-size:14px;line-height:21px",
		logo(96, 64, "left") + inP, orderDE, 63, 18, 18},
	{"Times New Roman", 300, 132, "font-family:'Times New Roman',Times,serif;font-size:16px;line-height:22px",
		logo(60, 60, "left") + inP, orderEN, 99, 27, 36},
	{"Courier New", 400, 108, "font-family:'Courier New',Courier,monospace;font-size:13px;line-height:18px",
		logo(60, 60, "left") + inP, orderEN, 54, 22, 22},
	{"no font", 300, 120, "font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderEN, 90, 25, 35},
	{"only a kind of font", 300, 120, "font-family:sans-serif;font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderDA, 60, 20, 20},
	{"font element", 300, 140, "font-size:14px;line-height:20px",
		logo(64, 64, "left") + inFont, orderDA, 75, 16, 22},
	{"wide card", 560, 90, "font-family:Arial,Helvetica,sans-serif;font-size:15px;line-height:22px",
		logo(120, 90, "left") + inP, orderDE, 45, 20, 20},
	{"narrow card", 200, 162, "font-family:Arial,Helvetica,sans-serif;font-size:13px;line-height:18px",
		logo(40, 40, "left") + inP, orderEN, 121, 31, 38},
	{"large picture", 320, 160, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		logo(160, 120, "left") + inP, orderEN, 80, 18, 18},
	{"short text", 300, 64, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderShort, 32, 8, 13},
	{"long text", 320, 162, "font-family:Arial,Helvetica,sans-serif;font-size:13px;line-height:18px",
		logo(72, 72, "left") + inP, orderEN + orderMore, 81, 30, 41},
	{"no picture", 300, 120, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		inP, orderEN, 90, 32, 42},
	{"no picture, German", 280, 126, "font-family:Georgia,serif;font-size:14px;line-height:21px",
		inP, orderDE, 52, 14, 21},
	{"bold", 300, 140, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px;font-weight:bold",
		logo(64, 64, "left") + inP, orderEN, 105, 33, 43},
	{"bold element, Verdana", 320, 114, "font-family:Verdana,Arial,sans-serif;font-size:13px;line-height:19px",
		logo(64, 64, "left") + inBold, orderDA, 47, 12, 17},
	{"some words in bold and in a colour", 300, 120, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderMarked, 90, 25, 35},
	{"capitals", 320, 133, "font-family:Arial,Helvetica,sans-serif;font-size:13px;line-height:19px;text-transform:uppercase",
		logo(64, 64, "left") + inP, orderEN, 66, 18, 21},
	{"no line height", 300, 96, "font-family:Arial,Helvetica,sans-serif;font-size:14px",
		logo(64, 64, "left") + inP, orderEN, 72, 25, 35},
	{"no line height, Verdana", 300, 96, "font-family:Verdana,Arial,sans-serif;font-size:13px",
		inP, orderDE, 37, 14, 21},
	{"small print", 320, 72, "font-family:Arial,Helvetica,sans-serif;font-size:16px",
		inSmall, orderDA, 54, 29, 29},
	{"table", 320, 100, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		cell("TEXT"), orderEN, 50, 18, 25},
	{"table with a picture", 340, 120, "font-family:Georgia,serif;font-size:14px;line-height:20px",
		cell(logo(64, 64, "left") + "TEXT"), orderDE, 75, 21, 28},
	{"picture in a row", 360, 140, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		flexRow("", photoBox+"<div>TEXT</div>"), orderEN, 105, 32, 40},
	{"picture in a cell, Verdana", 400, 114, "font-family:Verdana,Arial,sans-serif;font-size:13px;line-height:19px",
		oneRow(`cellpadding="0" cellspacing="0" border="0"`, `<td width="120" valign="top">`+photo+`</td><td valign="top">TEXT</td>`),
		orderDA, 47, 14, 23},
	{"Arial, Russian", 320, 120, "font-family:Arial,Helvetica,sans-serif;font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderRU, 90, 22, 29},
	{"Georgia, Greek", 340, 110, "font-family:Georgia,serif;font-size:15px;line-height:22px",
		logo(80, 60, "right") + inP, orderEL, 82, 19, 27},
	{"Verdana, Polish", 320, 114, "font-family:Verdana,Arial,sans-serif;font-size:13px;line-height:19px",
		logo(64, 64, "left") + inP, orderPL, 71, 13, 19},
	{"Times New Roman, Czech", 300, 110, "font-family:'Times New Roman',Times,serif;font-size:16px;line-height:22px",
		inP, orderCS, 82, 21, 30},
	{"Tahoma, Turkish", 300, 95, "font-family:Tahoma,Arial,sans-serif;font-size:13px;line-height:19px",
		logo(56, 40, "left") + inP, orderTR, 71, 15, 22},
	{"bold, Russian", 320, 133, "font-family:Verdana,Arial,sans-serif;font-size:13px;line-height:19px;font-weight:bold",
		logo(64, 64, "left") + inP, orderRU, 85, 19, 26},
	{"no font, Greek", 300, 120, "font-size:14px;line-height:20px",
		inP, orderEL, 75, 21, 27},
	{"Helvetica Neue", 340, 120, "font-family:'Helvetica Neue',Helvetica,Arial,sans-serif;font-size:14px;line-height:20px",
		logo(64, 64, "left") + inP, orderEN, 90, 30, 41},
	{"Helvetica Neue, no picture", 300, 132, "font-family:'Helvetica Neue',Helvetica,Arial,sans-serif;font-size:15px;line-height:22px",
		inP, orderDE, 99, 28, 34},
	// A line of this one is 16 px high on a screen with one dot to a px, and 17 px with two.
	{"Helvetica Neue, no line height", 340, 102, "font-family:'Helvetica Neue',Helvetica,Arial,sans-serif;font-size:14px",
		logo(72, 72, "left") + inP, orderDA, 72, 28, 34},
	{"bold element, Helvetica Neue", 300, 114, "font-family:'Helvetica Neue',Arial,sans-serif;font-size:13px;line-height:19px",
		inBold, orderEN, 85, 34, 43},
	{"Helvetica Neue, Russian", 320, 100, "font-family:'Helvetica Neue',Helvetica,Arial,sans-serif;font-size:14px;line-height:20px",
		inP, orderRU, 75, 22, 29},
	{"Geneva after Verdana", 300, 114, "font-family:Verdana,Geneva,sans-serif;font-size:13px;line-height:19px",
		inP, orderEN, 71, 23, 32},
	{"Geneva, picture", 340, 114, "font-family:Geneva,Verdana,sans-serif;font-size:13px;line-height:19px",
		logo(64, 64, "left") + inP, orderDE, 71, 18, 25},
	{"Geneva, no line height", 320, 75, "font-family:Verdana,Geneva,sans-serif;font-size:12px",
		inP, orderDA, 42, 16, 25},
	{"Geneva, Polish", 320, 95, "font-family:Geneva,Tahoma,Verdana,sans-serif;font-size:13px;line-height:19px",
		inP, orderPL, 57, 16, 16},
}

// oldCards are the cards that a browser shows less of when the message has no doctype: the table
// then starts with a font size of 16px, by the height of the box. shown and gone are as in
// orderCard, in Chromium, Firefox and WebKit.
var oldCards = map[string]struct{ shown, gone int }{
	"table, 50 px": {17, 23},
	// Only Firefox cuts off half of the last three words. In the others more than half is above the edge.
	"table, 100 px":                      {41, 44},
	"picture in a cell, Verdana, 47 px":  {12, 17},
	"picture in a cell, Verdana, 114 px": {28, 33},
}

// cardStarts are what stands before a card, and what that adds to the name of a test.
var cardStarts = []struct{ name, doctype string }{{"", ""}, {", with a doctype", "<!DOCTYPE html>"}}

var anyTag = regexp.MustCompile(`<[^>]*>`)

// read reads the card at a height. What is kept must be the first words of its text: kept is
// how many of them, and of how many the text has.
func (c orderCard) read(t *testing.T, doctype string, height int) (kept, of int, removed bool) {
	t.Helper()
	text, removed := HTML(doctype + fmt.Sprintf(`<div style="width:%dpx;height:%dpx;overflow:hidden;%s">%s</div>`,
		c.width, height, c.style, strings.Replace(c.in, "TEXT", c.text, 1)))
	got, want := strings.Fields(text), strings.Fields(anyTag.ReplaceAllString(c.text, ""))
	if len(got) > len(want) || !slices.Equal(got, want[:len(got)]) {
		t.Fatalf("read %q, want the first words of %q", got, want)
	}
	return len(got), len(want), removed
}

// A card that is as high as its text shows all of it, whichever of its fonts the reader has. Without
// a doctype the end of some of them is below the edge: see oldCards.
func TestHTMLKeepsAllTheTextOfACard(t *testing.T) {
	for _, c := range orderCards {
		for _, height := range []int{c.high, 2 * c.high} {
			name := fmt.Sprintf("%s, %d px", c.name, height)
			for _, start := range cardStarts {
				t.Run(name+start.name, func(t *testing.T) {
					kept, of, removed := c.read(t, start.doctype, height)
					if old, less := oldCards[name]; less && start.doctype == "" {
						if kept < old.shown || kept > old.gone || removed != (kept < of) {
							t.Errorf("%d of %d words are kept, removed: %v; want %d to %d", kept, of, removed, old.shown, old.gone)
						}
					} else if kept != of || removed {
						t.Errorf("%d of %d words are kept, removed: %v", kept, of, removed)
					}
				})
			}
		}
	}
}

// A card that is lower than its text shows the first lines of it, and no word below its edge.
func TestHTMLDropsTheTextBelowTheEdgeOfACard(t *testing.T) {
	for _, c := range orderCards {
		for _, start := range cardStarts {
			t.Run(c.name+start.name, func(t *testing.T) {
				shown, gone := c.shown, c.gone
				if old, less := oldCards[fmt.Sprintf("%s, %d px", c.name, c.cut)]; less && start.doctype == "" {
					shown, gone = old.shown, old.gone
				}
				kept, _, removed := c.read(t, start.doctype, c.cut)
				if kept > gone {
					t.Errorf("%d words are kept, and word %d is below the edge", kept, gone+1)
				}
				if kept < shown {
					t.Errorf("%d words are kept, and %d are shown", kept, shown)
				}
				if !removed {
					t.Error("removed is false")
				}
			})
		}
	}
}

// fontBox starts a box of a set size that cuts off what does not fit, with a font for its text.
func fontBox(w, h int, font string) string {
	return fmt.Sprintf(`<div style="overflow:hidden;width:%dpx;height:%dpx;font:%s">`, w, h, font)
}

const (
	arial16 = "16px/20px Arial"
	// tallPhoto is higher than the boxes below, so text that goes below it is cut off.
	tallPhoto = `<img align="left" width="200" height="100">`
)

// A line that does not wrap goes below a picture when it does not fit beside it, all of it.
func TestHTMLPutsALineThatDoesNotWrapBelowAFloat(t *testing.T) {
	box := fontBox(300, 40, arial16) + tallPhoto
	checkBoxes(t, false, []boxCase{
		{"part of a line", box + `<span style="white-space:nowrap">abcdefgh MARKER</span></div>`},
		{"paragraph", box + `<p style="margin:0;white-space:nowrap">Your order MARKER</p></div>`},
		{"pre", box + `<pre style="margin:0;font:16px Arial">Your order MARKER</pre></div>`},
		{"nobr", box + `<nobr>Your order MARKER</nobr></div>`},
	})
	box = fontBox(400, 40, arial16) + tallPhoto
	checkBoxes(t, true, []boxCase{
		{"part of a line that fits", box + `<span style="white-space:nowrap">Your order MARKER</span></div>`},
		{"paragraph that fits", box + `<p style="margin:0;white-space:nowrap">Your order MARKER</p></div>`},
		{"nobr that fits", box + `<nobr>Your order MARKER</nobr></div>`},
		{"bold line that fits", box + `<b style="white-space:nowrap">Your order MARKER</b></div>`},
		{"Georgia", fontBox(400, 40, "16px/20px Georgia,serif") + tallPhoto +
			`<span style="white-space:nowrap">Your order MARKER</span></div>`},
		{"font that is not in the table", fontBox(460, 40, "16px/20px Lato,sans-serif") + tallPhoto +
			`<span style="white-space:nowrap">Your order MARKER</span></div>`},
	})
}

// A word that does not fit beside a picture starts a new line when the line that it would be
// on has words. In Tahoma the last line beside this picture has a word, in Arial it has none.
func TestHTMLPutsAWordThatDoesNotFitBesideAFloatOnANewLine(t *testing.T) {
	const text = `<img style="float:left;width:130px;height:103px">Добро Der Fahrer ist mit Ihrem ` +
		"Paket unterwegs und kommt voraussichtlich am</div>"
	for height, shown := range map[int]bool{110: false, 140: true} {
		got, removed := HTML(fmt.Sprintf(`<div style="overflow:hidden;width:198px;height:%dpx;`+
			`padding:10px;font:13px/20px Tahoma,sans-serif">`, height) + text)
		if strings.Contains(got, "voraussichtlich") != shown || removed == shown {
			t.Errorf("%d high: text %q, removed %v, want the long word shown: %v", height, got, removed, shown)
		}
	}
}

// Letters with marks, fractions and signs like a long dash are wider than plain letters.
func TestHTMLGivesWideSignsTheirRoom(t *testing.T) {
	lato := fontBox(300, 20, "16px/20px Lato")
	checkBoxes(t, false, []boxCase{
		{"letters", lato + strings.Repeat("ŴĲǄ", 3) + " " + strings.Repeat("ŴĲǄ", 2) + "Ŵ MARKER</div>"},
		{"fractions", lato + strings.Repeat("½¼¾", 5) + " " + strings.Repeat("½¼¾", 4) + " MARKER</div>"},
		{"signs", fontBox(300, 20, arial16) + strings.Repeat("…—™", 3) + " " + strings.Repeat("…—™", 3) + " MARKER</div>"},
	})
	checkBoxes(t, false, []boxCase{
		{"capitals of another alphabet beside a picture", fontBox(300, 40, arial16) + tallPhoto + "ЩЩЩЩЩЩЩЩ MARKER</div>"},
		{"signs that are not in the table", lato + strings.Repeat("ℳ", 11) + " " + strings.Repeat("ℳ", 11) + " MARKER</div>"},
	})
	checkBoxes(t, true, []boxCase{
		{"signs beside a picture", fontBox(300, 40, arial16) + tallPhoto + "—™—™—™ MARKER</div>"},
		{"small letters of another alphabet beside a picture", fontBox(300, 40, arial16) + tallPhoto + "заказ MARKER</div>"},
	})
	for _, r := range "ŴĲǄǽʍ¼½¾…—™Ⅷ௵ꧏ" {
		if w := runeWidth(r); mostWidth(r, w) <= w {
			t.Errorf("%q can be %v wide, want more than %v", r, mostWidth(r, w), w)
		}
	}
	for _, r := range "\u200B\u2060" {
		if most := mostWidth(r, runeWidth(r)); most != 0 {
			t.Errorf("%U can be %v wide, want no room", r, most)
		}
	}
}

// A few signs are many times as wide as a letter, so where the text after one is is not known.
func TestHTMLDropsTextAfterAVeryWideSign(t *testing.T) {
	checkBoxes(t, false, []boxCase{
		{"beside a picture", fontBox(300, 40, arial16) + tallPhoto + "\uFDFD MARKER</div>"},
		{"words after it", fontBox(300, 20, arial16) + "\uFDFD and then a few more words MARKER</div>"},
		{"bold words after it", fontBox(300, 20, arial16) + "\uFDFD and then a few more <b>words MARKER</b></div>"},
		{"long dash", fontBox(300, 20, arial16) + "\u2E3B and then some more words here MARKER</div>"},
	})
	for _, r := range "\uFDFD\u2E3A\u2E3B\U00012031" {
		if !veryWide(r) {
			t.Errorf("%U is not taken as very wide", r)
		}
	}
	if veryWide('W') || veryWide('—') {
		t.Error("a letter or a dash is taken as very wide")
	}
}

// Capitals, bold letters, typewriter letters and enlarged text take more room than plain small
// letters, so a line holds fewer words of them.
func TestHTMLGivesWideLettersTheirRoom(t *testing.T) {
	capitals := `<span style="text-transform:uppercase">thank you for your new order</span> MARKER</div>`
	typed, verdana := "16px/20px 'Courier New',monospace", "bold 16px/20px Verdana,sans-serif"
	checkBoxes(t, false, []boxCase{
		{"enlarged", fontBox(300, 40, arial16) + `<span style="zoom:3">Thank you for your order</span> and for the kind MARKER</div>`},
		{"capitals", fontBox(300, 20, arial16) + capitals},
		{"capitals in a font that is not in the table", fontBox(300, 20, "16px/20px Lato,sans-serif") + capitals},
		{"typewriter", fontBox(300, 20, typed) + "illicit little lilies still MARKER</div>"},
		{"typewriter, no font named", fontBox(300, 20, "16px/20px monospace") + "illicit little lilies still MARKER</div>"},
		{"bold capitals", fontBox(300, 20, verdana) + "THANK YOU FOR YOUR NEW MARKER</div>"},
		{"bold element", fontBox(300, 20, "16px/20px Verdana,sans-serif") + "<b>THANK YOU FOR YOUR NEW MARKER</b></div>"},
	})
	checkBoxes(t, false, []boxCase{
		{"lines of the same length", fontBox(300, 60, arial16+";text-wrap-style:balance") + strings.Repeat("Thank you for your order today ", 3) + "and MARKER again for your order today and more of it</div>"},
		{"own font", `<style>@font-face{font-family:"Ari\61 l";src:url(a.woff)}</style>` + fontBox(300, 60, arial16) + strings.Repeat("Thank you for your order today ", 3) + "and MARKER again for your order today and more of it</div>"},
	})
	checkBoxes(t, true, []boxCase{
		{"lines as they come", fontBox(300, 60, arial16) + strings.Repeat("Thank you for your order today ", 3) + "and MARKER again for your order today and more of it</div>"},
		{"capitals on two lines", fontBox(300, 40, arial16) + capitals},
		{"typewriter on two lines", fontBox(300, 40, typed) + "illicit little lilies still MARKER</div>"},
		{"bold capitals on two lines", fontBox(300, 40, verdana) + "THANK YOU FOR YOUR NEW MARKER</div>"},
	})
}

// The fonts a style can end in: the ones it names, and what a mail app has when the reader
// has none of them.
func TestFontList(t *testing.T) {
	for v, want := range map[string]families{
		"arial, sans-serif":                              sansFonts,
		"helvetica, sans-serif":                          sansFonts,
		"verdana, arial, sans-serif":                     1<<verdana | sansFonts,
		`"trebuchet ms", georgia, serif`:                 1<<trebuchet | 1<<georgia | serifFonts,
		"'courier new', monospace":                       1<<courier | 1<<menlo,
		"tahoma":                                         1<<tahoma | sansFonts | serifFonts,
		"serif, verdana":                                 serifFonts,
		"monospace":                                      0,
		"lato, arial, sans-serif":                        0,
		"verdana, geneva, sans-serif":                    1<<verdana | sansFonts,
		"geneva, verdana, sans-serif":                    1<<geneva | 1<<verdana | sansFonts,
		"'helvetica neue', helvetica, arial, sans-serif": 1<<helveticaNeue | sansFonts,
		`"geneva"`:                                       1<<geneva | sansFonts | serifFonts,
		`"geneva`:                                        0,
	} {
		if got := fontList(v); got != want {
			t.Errorf("%s: fonts %b, want %b", v, got, want)
		}
	}
}

func TestAFontFaceWithTheNameOfAKnownFont(t *testing.T) {
	for face, want := range map[string]bool{
		`font-family:Arial`:                       true,
		`font-family:"ARIAL"`:                     true,
		`font-family:Ari\61l`:                     true,
		`font-family:"Ari\61 l"`:                  true,
		"font-family:trebuchet\n  ms":             true,
		`font-family:trebuchet/**/ ms`:            true,
		`font-family:"Trebuchet\20 MS"`:           true,
		"font-family:\"Trebu\\\nchet MS\"":        true,
		`font-family:Timeſ New Roman`:             true,
		`font-family:"\54 ime\17f  New Roman"`:    true,
		`font-family:"sans-serif"`:                true,
		`src:url(x.woff);font-family:'serif'`:     true,
		`font-family:"Open Sans";src:url(x)`:      false,
		`font-family:"Noto Serif";src:url(serif)`: false,
	} {
		sh := newSheet()
		sh.parse("@font-face{"+face+"}", 0, 0)
		if sh.reflows != want {
			t.Errorf("%s: got %v, want %v", face, sh.reflows, want)
		}
	}
}

func TestFontWeight(t *testing.T) {
	for v, want := range map[string]uint8{
		"normal": weightRegular, "400": weightRegular, "4e2": weightRegular, "400.0": weightRegular, "+400": weightRegular,
		"450": weightRegular | weightBetween, "500": weightRegular | weightBetween, "501": weightBold, "600": weightBold,
		"bold": weightBold, "900": weightBold, "1e3": weightBold, "300": 0, "lighter": 0, "calc(400)": 0,
	} {
		var face typeface
		if face.weight(v); face.weights != want {
			t.Errorf("font-weight %s: %d, want %d", v, face.weights, want)
		}
	}
	// Bolder than a weight that is not known is not known either.
	for from, want := range map[uint8]uint8{weightRegular: weightBold, weightBold: weightBold, 0: 0} {
		face := typeface{weights: from}
		if face.weight("bolder"); face.weights != want {
			t.Errorf("bolder than %d: %d, want %d", from, face.weights, want)
		}
	}
}

// How wide a word is in a font, against what a browser measures. A font can set two letters
// closer than their widths say, so the word can be a little narrower than counted here.
func TestWidthsOfAWord(t *testing.T) {
	for _, w := range []struct {
		font   family
		weight uint8
		size   float64
		word   string
		px     float64
	}{
		{arial, weightRegular, 14, "Thank", 38.91}, {helvetica, weightRegular, 14, "Thank", 38.91},
		{arial, weightBold, 14, "Thank", 41.23}, {georgia, weightRegular, 16, "warehouse", 75.94},
		{verdana, weightRegular, 12, "Bestellung", 62.75}, {verdana, weightBold, 12, "YOU", 28.79},
		{tahoma, weightRegular, 13, "følge", 28.07}, {trebuchet, weightRegular, 15, "sorgfältig", 63.08},
		{timesNew, weightRegular, 16, "parcel", 39.08}, {times, weightRegular, 16, "parcel", 39.08},
		{courier, weightRegular, 13, "order", 39.01}, {menlo, weightRegular, 13, "order", 39.13},
		{arial, weightRegular, 14, "Спасибо", 56.10}, {helvetica, weightRegular, 14, "Спасибо", 56.42},
		{arial, weightBold, 14, "Щука", 36.85}, {verdana, weightBold, 13, "ЗАКАЗ", 48.58},
		{georgia, weightRegular, 15, "παραγγελία", 78.46}, {times, weightRegular, 16, "Σας", 26.65},
		{timesNew, weightBold, 16, "ΑΎΡΙΟ", 53.84}, {timesNew, weightRegular, 16, "objednávku", 74.65},
		{tahoma, weightRegular, 13, "teşekkür", 48.72}, {trebuchet, weightRegular, 14, "Dziękujemy", 72.86},
		{courier, weightRegular, 13, "zboží", 39.01}, {menlo, weightRegular, 13, "заказ", 39.13},
		{helveticaNeue, weightRegular, 14, "Thank", 38.39}, {helveticaNeue, weightRegular, 14, "Bestellung", 65.86},
		{helveticaNeue, weightRegular, 14, "YOU", 29.83}, {helveticaNeue, weightRegular, 14, "Спасибо", 56.83},
		{helveticaNeue, weightRegular, 14, "παραγγελία", 71.73}, {helveticaNeue, weightRegular, 14, "Dziękujemy", 71.83},
		{helveticaNeue, weightBold, 14, "Bestellung", 70.77}, {helveticaNeue, weightBold, 14, "YOU", 30.61},
		{helveticaNeue, weightBold, 14, "Спасибо", 60.06}, {geneva, weightRegular, 13, "Thank", 37.69},
		{geneva, weightRegular, 13, "warehouse", 67.00}, {geneva, weightRegular, 13, "YOU", 26.16},
		{geneva, weightRegular, 13, "Спасибо", 53.81}, {geneva, weightRegular, 13, "παραγγελία", 78.59},
		{geneva, weightRegular, 14, "Dziękujemy", 77.06},
	} {
		c := computed{font: w.size, typeface: typeface{set: 1 << w.font, weights: w.weight}}
		var e extent
		_, known := c.widths(w.word, 0, true, c.typeface.set, &e)
		ok := known == len(w.word)
		if got := e.hi[w.font]; !ok || got < w.px-0.02 || got > w.px+0.2 || e.lo > w.px || e.lo < w.px*0.7 {
			t.Errorf("%s in font %d at %v px: %v to %v px wide, known: %v, want %v", w.word, w.font, w.size, e.lo, got, ok, w.px)
		}
	}
	// In two fonts it is as wide as in the wider one at most, and as in the narrower one at least.
	c := computed{font: 12, typeface: typeface{set: 1<<verdana | 1<<arial, weights: weightRegular}}
	var e extent
	c.widths("Bestellung", 0, true, c.typeface.set, &e)
	if e.most() < 62.75 || e.hi[arial] > 57 || e.lo > e.hi[arial] {
		t.Errorf("Bestellung in Verdana or Arial: %v to %v px wide, in Arial %v", e.lo, e.most(), e.hi[arial])
	}
	for _, word := range []string{"Ǆemal", "你好", "\uFDFD"} {
		if _, known := c.widths(word, 0, true, c.typeface.set, &e); known == len(word) {
			t.Errorf("%s has a known width", word)
		}
	}
	// Where the fonts do not agree with themselves, or with the reader's language, it is not known.
	for name, c := range map[string]computed{
		"slanted Cyrillic":          {font: 14, typeface: typeface{set: 1 << arial, weights: weightRegular, slanted: true}},
		"Greek in capitals":         {font: 14, typeface: typeface{set: 1 << arial, weights: weightRegular, cases: caseUpper}},
		"a typewriter font":         {font: 14, typeface: typeface{set: 1 << courier, weights: weightRegular}},
		"a font without the letter": {font: 14, typeface: typeface{set: 1 << trebuchet, weights: weightRegular}},
	} {
		word := map[string]string{"Greek in capitals": "αύριο", "a font without the letter": "Ѝ"}[name]
		if word == "" {
			word = "заказ"
		}
		if _, known := c.widths(word, 0, true, c.typeface.set, &e); known == len(word) {
			t.Errorf("%s: %s has a known width", name, word)
		}
	}
	slanted := computed{font: 14, typeface: typeface{set: 1 << arial, weights: weightRegular, slanted: true}}
	if _, known := slanted.widths("order", 0, true, 1<<arial, &e); known != len("order") {
		t.Error("a slanted word in Arial has no known width")
	}
}

// A font can have letters of a weight or a slant that are not in the table.
func TestFacesOfAFontThatAreInTheTable(t *testing.T) {
	sheet := newSheet()
	for _, f := range []struct {
		name string
		face typeface
		want bool
	}{
		{"Helvetica Neue", typeface{set: 1 << helveticaNeue, weights: weightRegular}, true},
		{"bold Helvetica Neue", typeface{set: 1 << helveticaNeue, weights: weightBold}, true},
		{"Helvetica Neue between regular and bold", typeface{set: 1 << helveticaNeue, weights: weightRegular | weightBetween}, false},
		{"Arial between regular and bold", typeface{set: 1 << arial, weights: weightRegular | weightBetween}, true},
		{"slanted Helvetica Neue", typeface{set: 1 << helveticaNeue, weights: weightRegular, slanted: true}, false},
		{"Geneva", typeface{set: 1 << geneva, weights: weightRegular}, true},
		{"slanted Geneva", typeface{set: 1 << geneva, weights: weightRegular, slanted: true}, true},
		{"bold Geneva", typeface{set: 1 << geneva, weights: weightBold}, false},
		{"bold Geneva or Verdana", typeface{set: 1<<geneva | 1<<verdana, weights: weightBold}, false},
	} {
		c := computed{font: 14, sheet: sheet, typeface: f.face}
		if got := c.inTable() != 0; got != f.want {
			t.Errorf("%s: in the table %v, want %v", f.name, got, f.want)
		}
		if block := c.strut(); f.want && f.face.set&block.set == 0 {
			t.Errorf("%s: the height of a line of it is not known", f.name)
		}
	}
	slanted := computed{font: 14, typeface: typeface{set: 1 << helveticaNeue, weights: weightRegular, slanted: true}}
	if slanted.strut().set != 0 {
		t.Error("the height of a line of slanted Helvetica Neue is taken as known")
	}
}

// How high a line is that a style leaves to the font, against what a browser makes it.
func TestLineHeightOfAFont(t *testing.T) {
	for _, l := range []struct {
		font     family
		weight   uint8
		size, px float64
	}{
		{arial, weightRegular, 16, 18}, {helvetica, weightRegular, 14, 16}, {timesNew, weightRegular, 16, 18},
		{times, weightRegular, 16, 18}, {verdana, weightRegular, 12, 15}, {georgia, weightRegular, 15, 17},
		{tahoma, weightRegular, 13, 16}, {trebuchet, weightRegular, 14, 16}, {courier, weightRegular, 13, 15},
		{menlo, weightRegular, 13, 15}, {arial, weightBold, 16, 18}, {geneva, weightRegular, 13, 17},
		{geneva, weightRegular, 14, 19}, {helveticaNeue, weightRegular, 14, 16}, {helveticaNeue, weightBold, 14, 17},
		{helveticaNeue, weightRegular, 15, 17}, {helveticaNeue, weightBold, 15, 18}, {helveticaNeue, weightRegular, 12, 14},
		{helveticaNeue, weightBold, 12, 15},
	} {
		if r := reachOf(1<<l.font, l.size, l.weight); r.lo > l.px || r.hi < l.px || r.hi > l.px+1 {
			t.Errorf("font %d at %v px: a line is %v to %v px high, want %v", l.font, l.size, r.lo, r.hi, l.px)
		}
	}
}

// A style that does not name its fonts in a valid way leaves the font as it was, as a mail app
// does, and so does a font element.
func TestHTMLLeavesOutAFontListThatIsNotValid(t *testing.T) {
	const text = "Thank you for the order and MARKER"
	box := fontBox(300, 20, "16px/20px Verdana,sans-serif")
	styled := func(style string) string { return box + `<span style="` + style + `">` + text + "</span></div>" }
	faced := func(face string) string { return box + `<font face="` + face + `">` + text + "</font></div>" }
	checkBoxes(t, false, []boxCase{
		{"two quotes after the name", styled("font-family:arial''")},
		{"comma after the name", styled("font-family:arial,")},
		{"comma before the name", styled("font-family:,arial")},
		{"number after the name", styled("font-family:arial 12")},
		{"in the short form", styled("font:16px/20px arial''")},
		{"in the short form, with a smaller size", styled("font:8px/20px arial''")},
		{"short form with two weights", styled("font:500 600 8px/20px arial")},
		{"short form with two slants", styled("font:italic oblique 8px/20px arial")},
		{"short form with two widths", styled("font:condensed expanded 8px/20px arial")},
		{"short form with a weight that is too large", styled("font:1001 8px/20px arial")},
		{"short form with letters that lean too far", styled("font:oblique 91deg 8px/20px arial")},
		{"short form with an angle that mail apps read in two ways", styled("font:oblique 100grad 8px/20px arial")},
		{"short form with letters that lean, with a larger size", styled("font:oblique 10deg 40px/20px arial")},
		{"font element", faced("arial''")},
		{"font element, comma after the name", faced("arial,")},
		{"font element, a word for any property", faced("initial")},
		{"no font named", box + text + "</div>"},
	})
	checkBoxes(t, true, []boxCase{
		{"name", styled("font-family:arial")},
		{"name in quotes", styled("font-family:'arial'")},
		{"name with an escape", styled(`font-family:ari\61l`)},
		{"two names", styled("font-family:arial,helvetica")},
		{"in the short form", styled("font:16px/20px arial")},
		{"short form with a weight and a slant", styled("font:italic 500 small-caps 8px/20px arial")},
		{"short form with a weight and the word for the usual", styled("font:normal bold normal 8px/20px arial")},
		{"short form with letters that lean", styled("font:bold oblique 10deg 8px/20px arial")},
		{"font element", faced("arial")},
		{"font element, name in quotes", faced("'arial'")},
	})
	for v, want := range map[string]bool{
		"arial": true, "trebuchet ms, 'arial'": true, `"a,b"`: true, "-arial": true,
		"arial''": false, "arial,": false, ",arial": false, "arial,,serif": false, "arial 12": false, "1arial": false,
		`"arial" b`: false, "arial, inherit": false, "arial!": false, "": false,
	} {
		if got := validFontFamily(v); got != want {
			t.Errorf("font-family %q is valid: %v, want %v", v, got, want)
		}
	}
}

// A weight that is not a number as a style writes one leaves the weight as it was.
func TestHTMLLeavesOutAFontWeightThatIsNotValid(t *testing.T) {
	const text = "Thank you for your order MARKER"
	box := fontBox(300, 20, "bold 16px/20px Verdana,sans-serif")
	styled := func(weight string) string {
		return box + `<span style="font-weight:` + weight + `">` + text + "</span></div>"
	}
	checkBoxes(t, false, []boxCase{
		{"dot after the number", styled("400.")},
		{"number in another base", styled("0x19p4")},
		{"number with a unit", styled("400px")},
		{"too large", styled("1001")},
		{"no weight", box + text + "</div>"},
	})
	checkBoxes(t, true, []boxCase{
		{"number", styled("400")},
		{"number with an exponent", styled("4e2")},
		{"number with a sign", styled("+400")},
		{"number with a fraction", styled("400.0")},
		{"word", styled("normal")},
	})
	for v, want := range map[string]bool{
		"400": true, "4e2": true, "+400": true, "400.0": true, "1": true, "1000": true, "bolder": true, "calc(300 + 100)": true,
		"400.": false, "0x19p4": false, "400px": false, "400%": false, "1001": false, "0": false, "0.5": false, "heavy": false,
	} {
		if got := validFontWeight(v); got != want {
			t.Errorf("font-weight %q is valid: %v, want %v", v, got, want)
		}
	}
}

// A mark can turn a sign into a picture of it, which is wider, and a mark that the font of a
// letter does not have can move the letter to another font. The word is wider then, but not so
// wide that the words after it are lost.
func TestHTMLGivesASignWithAMarkItsRoom(t *testing.T) {
	box, lato := fontBox(300, 20, arial16), fontBox(300, 20, "16px/20px Lato,sans-serif")
	checkBoxes(t, false, []boxCase{
		{"digits as pictures", box + strings.Repeat("1\uFE0F", 22) + " MARKER</div>"},
		{"signs as pictures", box + strings.Repeat("©\uFE0F", 17) + " MARKER</div>"},
		{"signs as pictures, font that is not in the table", lato + strings.Repeat("©\uFE0F", 17) + " MARKER</div>"},
		{"letters in a ring", box + strings.Repeat("a\u20DD", 16) + " MARKER</div>"},
		{"letters with a mark below", box + strings.Repeat("a\u1AB0", 16) + " MARKER</div>"},
		{"digits that the style asks for as pictures", box + `<span style="font-variant-emoji:emoji">` +
			strings.Repeat("1", 22) + "</span> MARKER</div>"},
		{"the same in a style sheet", "<style>.e{font-variant-emoji:emoji}</style>" + box + `<span class="e">` +
			strings.Repeat("1", 22) + "</span> MARKER</div>"},
		{"a line that cannot wrap, beside a picture", fontBox(360, 40, arial16) + tallPhoto +
			`<span style="white-space:nowrap">MARKER ` + strings.Repeat("1\uFE0F", 6) + "</span></div>"},
	})
	high, highLato := fontBox(300, 200, arial16), fontBox(300, 200, "16px/20px Lato,sans-serif")
	var shown []boxCase
	for _, sign := range []string{"Acme®\uFE0F", "1\uFE0F\u20E3", "Andre\u0301"} {
		text := sign + " mail and the parcel leaves our warehouse tomorrow MARKER</div>"
		shown = append(shown, boxCase{sign, high + text}, boxCase{sign + ", font that is not in the table", highLato + text},
			boxCase{sign + ", no height", `<div style="width:300px;overflow:hidden">` + text})
	}
	checkBoxes(t, true, append(shown, []boxCase{
		{"picture of a heart", box + "We ❤\uFE0F you and all of you MARKER</div>"},
		{"picture of a face, font that is not in the table", lato + "We 😀\uFE0F you and MARKER</div>"},
		{"digits that the style asks for as text", box + `<span style="font-variant-emoji:text">` +
			strings.Repeat("1", 22) + "</span> MARKER</div>"},
		{"soft hyphens", box + "Thank you for the or\u00ADder and MARKER</div>"},
	}...))
	for _, r := range "\u00AD\u034F\u200B\u200D\u2060\uFE00\uFEFF" {
		if !takesNoRoom(r) || shifts("a", r) {
			t.Errorf("%U can take room", r)
		}
	}
	for _, r := range "\u0301\u0336\u0489\u1AB0\u20DD\u20E3\uFE20" {
		if takesNoRoom(r) || !shifts("a", r) {
			t.Errorf("%U takes no room on a letter", r)
		}
	}
	if !shifts("1", 0xFE0F) || !shifts("©", 0xFE0F) || shifts("❤", 0xFE0F) || shifts("😀", 0xFE0F) {
		t.Error("the mark for a picture: want a digit or a small sign to be wider with it, and a picture as wide")
	}
}

// Text in columns, with marks above its letters, or with a border at the end of an element
// takes more room than the same text without.
func TestHTMLGivesColumnsAndEmphasisMarksTheirRoom(t *testing.T) {
	const text = "Thank you for the order and MARKER"
	const long = "Thank you for the order and for the kind words you sent us last week, we read them all to the team MARKER"
	box, high := fontBox(300, 20, arial16), fontBox(300, 60, arial16)
	in := func(style string) string { return box + `<div style="` + style + `">` + text + "</div></div>" }
	border := func(style string) string {
		return box + `<span style="` + style + `">Thank you for</span> the order and MARKER</div>`
	}
	marked := func(style string) string { return high + `<span style="` + style + `">` + long + "</span></div>" }
	var hidden, shown []boxCase
	for _, style := range []string{
		"column-count:2", "columns:2", "column-width:100px", "-webkit-column-count:2", "-webkit-columns:2",
		"-webkit-column-width:100px", "-webkit-logical-width:150px", "-webkit-max-logical-width:150px",
	} {
		hidden = append(hidden, boxCase{style, in(style)})
	}
	for _, style := range []string{
		"border-inline-end:150px solid", "-webkit-border-end:150px solid",
		"border-inline-end-width:150px;border-inline-end-style:solid",
		"-webkit-border-end-width:150px;-webkit-border-end-style:solid",
	} {
		hidden = append(hidden, boxCase{style, border(style)})
	}
	for _, style := range []string{
		"text-emphasis:filled", "text-emphasis-style:dot", "-webkit-text-emphasis:filled", "-webkit-text-emphasis-style:dot",
	} {
		hidden = append(hidden, boxCase{style, marked(style)})
	}
	// One column stays beside a picture and does not go on under it.
	beside := func(style string) string {
		return fontBox(250, 200, "font:14px/20px Arial") + `<img src="a.png" width="80" height="40" style="float:left"><div style="` + style + `">` +
			strings.Repeat("Thank you for the order and for the kind words. ", 6) + "MARKER</div></div>"
	}
	for _, style := range []string{"column-count:1", "columns:1", "-webkit-column-count:1", "-webkit-columns:1"} {
		hidden = append(hidden, boxCase{style + " beside a picture", beside(style)})
	}
	hidden = append(hidden, boxCase{"columns in a style sheet", "<style>.c{columns:2}</style>" + box + `<div class="c">` + text + "</div></div>"})
	checkBoxes(t, false, hidden)

	for _, style := range []string{
		"column-count:auto", "columns:auto", "-webkit-logical-width:auto",
		"column-count:1", "columns:1", "-webkit-column-count:1", "-webkit-columns:1",
	} {
		shown = append(shown, boxCase{style, in(style)})
	}
	shown = append(shown, boxCase{"no column beside a picture", beside("color:black")})
	shown = append(shown, boxCase{"one column on a phone", "<style>@media (max-width:600px){.c{column-count:1}}</style>" + box + text + "</div>"})
	for _, style := range []string{"border-inline-end:0", "border-inline-end:none", "border-inline-end-color:red"} {
		shown = append(shown, boxCase{style, border(style)})
	}
	for _, style := range []string{"text-emphasis:none", "text-emphasis-color:red", "text-emphasis-position:under"} {
		shown = append(shown, boxCase{style, marked(style)})
	}
	checkBoxes(t, true, shown)
}

// Helvetica Neue has letters of a weight between regular and bold, which are wider than the
// regular ones, and its bold letters are wider again.
func TestHTMLGivesEachWeightOfAFontItsRoom(t *testing.T) {
	box := func(w int, weight string) string {
		return fontBox(w, 20, weight+" 16px/20px 'Helvetica Neue',Helvetica,Arial,sans-serif") +
			"Thank you for the order and all the MARKER</div>"
	}
	checkBoxes(t, false, []boxCase{{"between regular and bold", box(320, "500")}, {"bold", box(320, "bold")}})
	checkBoxes(t, true, []boxCase{{"regular", box(320, "400")}, {"bold in a wider box", box(340, "bold")}})
}

// Guard against runaway growth of the embedded font width and kerning tables.
func TestFontTableSizeGuard(t *testing.T) {
	total := 0
	for _, rows := range fontRows {
		for _, r := range rows {
			total += len(r)
		}
	}
	for _, rows := range kernRows {
		for _, r := range rows {
			total += len(r)
		}
	}
	for _, rows := range sfSizeRows {
		for _, r := range rows {
			total += len(r)
		}
	}
	const maxBytes = 64 * 1024
	if total > maxBytes {
		t.Fatalf("total font table size %d bytes exceeds cap %d bytes", total, maxBytes)
	}
}

// San Francisco (-apple-system / BlinkMacSystemFont) widths vary by optical size.
func TestSanFranciscoOpticalSizesAndFallbacks(t *testing.T) {
	// Font-family resolution: -apple-system and BlinkMacSystemFont resolve to sanFrancisco,
	// while Segoe UI and unknown fonts stay on the safe estimate (0).
	for v, want := range map[string]families{
		"-apple-system, sans-serif":                     1<<sanFrancisco | sansFonts,
		"BlinkMacSystemFont, sans-serif":                1<<sanFrancisco | sansFonts,
		"-apple-system, BlinkMacSystemFont, sans-serif": 1<<sanFrancisco | sansFonts,
		`"Segoe UI", sans-serif`:                        0,
		"-apple-system, 'Segoe UI', sans-serif":         0,
		"Roboto, sans-serif":                            0,
	} {
		if got := fontList(strings.ToLower(v)); got != want {
			t.Errorf("fontList(%q) = %b, want %b", v, got, want)
		}
	}

	// Measured CoreText widths for San Francisco across optical sizes 11, 13, 16, 20, 28 px.
	for _, w := range []struct {
		weight uint8
		size   float64
		word   string
		px     float64
	}{
		{weightRegular, 11, "Thank", 32.23}, {weightRegular, 11, "Bestellung", 55.17},
		{weightRegular, 13, "Thank", 37.32}, {weightRegular, 13, "Bestellung", 63.67},
		{weightRegular, 16, "Thank", 44.84}, {weightRegular, 16, "Bestellung", 76.18},
		{weightRegular, 16, "warehouse", 78.89}, {weightRegular, 16, "følge", 36.27},
		{weightRegular, 20, "Thank", 54.50}, {weightRegular, 20, "Bestellung", 91.97},
		{weightRegular, 28, "Thank", 75.67}, {weightRegular, 28, "Bestellung", 126.79},
		{weightBold, 11, "Thank", 34.54}, {weightBold, 11, "Bestellung", 59.58},
		{weightBold, 13, "Thank", 40.05}, {weightBold, 13, "Bestellung", 68.88},
		{weightBold, 16, "Thank", 48.20}, {weightBold, 16, "Bestellung", 82.59},
		{weightBold, 16, "warehouse", 85.06}, {weightBold, 16, "YOU", 34.47},
		{weightBold, 20, "Thank", 58.71}, {weightBold, 20, "Bestellung", 100.22},
		{weightBold, 28, "Thank", 81.62}, {weightBold, 28, "Bestellung", 139.38},
	} {
		c := computed{font: w.size, typeface: typeface{set: 1 << sanFrancisco, weights: w.weight}}
		var e extent
		_, known := c.widths(w.word, 0, true, c.typeface.set, &e)
		ok := known == len(w.word)
		if got := e.hi[sanFrancisco]; !ok || got < w.px-0.02 || got > w.px+1.0 || e.lo > w.px+0.02 || e.lo < w.px*0.7 {
			t.Errorf("%s in SF weight %d at %v px: %v to %v px (known %v), want %v", w.word, w.weight, w.size, e.lo, got, ok, w.px)
		}
	}

	// Excluded characters and non-Latin-1 scripts fall back safely (not known).
	c := computed{font: 16, typeface: typeface{set: 1 << sanFrancisco, weights: weightRegular}}
	var e extent
	for _, word := range []string{"1\u00b2", "a\u00aa", "Спасибо", "παραγγελία", "你好"} {
		if _, known := c.widths(word, 0, true, c.typeface.set, &e); known == len(word) {
			t.Errorf("%s in SF unexpectedly had a known width", word)
		}
	}

	// Slanted and intermediate weights fall back safely.
	sheet := newSheet()
	for _, f := range []typeface{
		{set: 1 << sanFrancisco, weights: weightRegular, slanted: true},
		{set: 1 << sanFrancisco, weights: weightRegular | weightBetween},
	} {
		cf := computed{font: 16, sheet: sheet, typeface: f}
		if cf.inTable() != 0 {
			t.Errorf("SF face %+v unexpectedly stayed in table", f)
		}
	}

	// End-to-end check at multiple sizes for -apple-system and fallback controls.
	for _, size := range []int{11, 16, 28} {
		t.Run(fmt.Sprintf("apple-system %dpx keeps text", size), func(t *testing.T) {
			src := fmt.Sprintf(`<div style="overflow:hidden;width:300px;height:%dpx;font:%dpx/%dpx -apple-system,Arial,sans-serif">Thank you for your order</div>`,
				size*4, size, size+6)
			got, removed := HTML(src)
			if got != "Thank you for your order" || removed {
				t.Errorf("HTML = %q, removed %v; want kept without flag", got, removed)
			}
		})
	}
	// Line height from CoreText ascent+descent (1980+432)/2048 ≈ 1.1777em.
	if r := reachOf(1<<sanFrancisco, 16, weightRegular); r.lo > 19 || r.hi < 19 || r.hi > 20 {
		t.Errorf("SF at 16px line height %v..%v, want ~19px", r.lo, r.hi)
	}
}
