// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// prop is a CSS property this package reads. Every other property is ignored.
type prop uint8

const (
	pDisplay prop = iota
	pContentVisibility
	pOpacity
	pOpacityWebkit // the same in a mail app that also reads it under the name -webkit-opacity
	pFilter
	pZoom
	pOverflowX
	pOverflowY
	pTallX // the same as pOverflowX and pOverflowY where the lines go up and down
	pTallY
	pHeight
	pMaxHeight
	pWidth
	pMaxWidth
	pPosition
	pLeft
	pTop
	pRight
	pBottom
	pLeftRTL // the same as pLeft in an element whose text goes from right to left
	pRightRTL
	pBlockStart // the same as pTop and pBottom when set by a name that follows the text
	pBlockEnd
	pTextIndent
	pMarginLeft
	pMarginTop
	pTransform
	pTransformMoz // the same in a mail app that also reads it under the name -moz-transform
	pOriginX
	pOriginY
	pOriginXAlt
	pOriginYAlt
	pScale
	pTranslate
	pOffsetPath // a path that the box is moved along, or "none": see offsetDecl
	pRotate
	pClip
	pClipPath
	pBlend
	pMask
	pBgColour
	pBgImage
	pMinHeight
	pMarginBottom
	pPadTop
	pPadRight
	pPadBottom
	pPadLeft
	pBoxSizing
	pFloat
	pFlexDirection
	pContain
	pLineClamp
	pBackface
	pMarginRight
	pMinWidth
	pJustify
	pAlignItems
	pAlignContent
	pAlignSelf
	pJustifySelf
	pJustifyItems
	pFlexWrap
	pOrder
	pPlace     // set by a place in a grid
	pFar       // set when that place can leave the first row or the first column
	pGridStart // the line where the box starts in a grid, and the one where it ends
	pGridEnd
	pGridRow // set by a place in the rows of a grid
	pGapX
	pGapY
	pOdd      // set by a property that is not read here and can change a width: see oddDecl and shapeOf
	pOddLine  // the same for a border
	pOddShape // the same for aspect-ratio
	pMotion   // the animations it asks for: see walker.stirs
	pPace     // how they run, by a name that says one thing of it: see paceOf
	pClear
	pClearFirst  // set when a box first in the element, from ::before, can go below the floats
	pClearLast   // the same for one from ::after
	pColumns     // set to severalColumns when text is set in columns, or to how many: see columnCount
	pColumnWide  // set when a style says how wide the columns are at least
	pGridColumns // the same for a grid
	pGridFlow    // set when each box in a grid gets a column of its own
	pGridAuto    // grid-auto-columns, the width of the columns that no list names
	pGridTracks  // raw grid-template-columns tracks when simple enough to solve
	pGridRows    // grid-template-rows when set
	pGridMore    // grid-auto-rows when set
	pGridAreas   // grid-template-areas when set
	pIntrinsic   // the height of a box that counts as empty
	pOldBox      // set to oldBox or oldInline by the display value that line-clamp needs
	pOrient
	pEdge    // set to edgeLine by a border above the box: see edgeDecl
	pEdgeLow // the same for the border below it
	pVAlign
	pGrow // flex-grow, flex-shrink and flex-basis
	pShrink
	pBasis
	pLineTop // the width of the border on each side, and its style: see border.go
	pLineRight
	pLineBottom
	pLineLeft
	pDrawTop
	pDrawRight
	pDrawBottom
	pDrawLeft
	pCollapse // border-collapse
	pTableLayout
	pAppearance
	pColumnHeight // how high the columns are, when that is not the height of the box
	pBreakBefore  // where a column can end: see breakDecl
	pBreakAfter
	pBreakInside
	pShape // aspect-ratio: see shapeDecl
	// The properties from here on are inherited.
	pVisibility
	pFontSize
	pColour
	pFill
	pWhiteSpace
	pTextWrap
	pKeepLines // set by orphans and widows that keep more lines together than usual
	pTextAlign
	pLastLine // text-align-last
	pDirection
	pTurned // set by a writing-mode with lines from top to bottom
	pLineHeight
	pLetterSpacing
	pWordSpacing
	pTabSize
	pWordBreak
	pOverflowWrap
	pLineBreak
	pFontFamily
	pFontWeight
	pFontStyle
	pTextTransform
	pSecurity
	pScheme
	pCaptionSide
	pListStyleType
	pListStylePosition
	pSpreadX // border-spacing: see spacing.go
	pSpreadY
	nProps
)

const firstInherited = pVisibility

// decl is one valid declaration of a read property. A shorthand becomes several.
type decl struct {
	p         prop
	v         string
	important bool
	quirk     bool  // valid only in a mail app that reads the message the way old pages are read
	old       bool  // under a name only old browsers read, so the one beside it with the plain name wins
	doubt     bool  // a browser may drop it, and then an earlier one holds
	reset     bool  // it comes from "all"
	log       uint8 // logical axis flags: see logBlock and friends
}

const (
	logBlock uint8 = 1 << iota
	logInline
	logInlineStart
	logInlineEnd
)

// logicalAxis returns the logical axis flag for a CSS property name before alias expansion.
func logicalAxis(name string) uint8 {
	switch name {
	case "block-size", "max-block-size", "min-block-size", "contain-intrinsic-block-size",
		"margin-block", "margin-block-start", "margin-block-end", "-webkit-margin-before", "-webkit-margin-after",
		"-webkit-logical-height", "-webkit-min-logical-height", "-webkit-max-logical-height", "-webkit-padding-before", "-webkit-padding-after",
		"padding-block", "padding-block-start", "padding-block-end",
		"border-block", "border-block-width", "border-block-style",
		"border-block-start", "border-block-start-width", "border-block-start-style",
		"border-block-end", "border-block-end-width", "border-block-end-style",
		"-webkit-border-before", "-webkit-border-before-width", "-webkit-border-before-style",
		"-webkit-border-after", "-webkit-border-after-width", "-webkit-border-after-style":
		return logBlock
	case "inline-size", "max-inline-size", "min-inline-size",
		"-webkit-logical-width", "-webkit-min-logical-width", "-webkit-max-logical-width",
		"margin-inline", "padding-inline",
		"border-inline", "border-inline-width", "border-inline-style":
		return logInline
	case "margin-inline-start", "-webkit-margin-start", "padding-inline-start", "-webkit-padding-start",
		"border-inline-start", "border-inline-start-width", "border-inline-start-style",
		"-webkit-border-start", "-webkit-border-start-width", "-webkit-border-start-style",
		"-moz-border-start", "-moz-border-start-width", "-moz-border-start-style":
		return logInlineStart
	case "margin-inline-end", "-webkit-margin-end", "padding-inline-end", "-webkit-padding-end",
		"border-inline-end", "border-inline-end-width", "border-inline-end-style",
		"-webkit-border-end", "-webkit-border-end-width", "-webkit-border-end-style",
		"-moz-border-end", "-moz-border-end-width", "-moz-border-end-style":
		return logInlineEnd
	}
	return 0
}

// nestedRule is a style rule written inside another rule.
type nestedRule struct{ prelude, body string }

// aliases maps another name of a property to the name read here.
var aliases = map[string]string{
	"-webkit-transform": "transform", "-ms-transform": "transform",
	"-o-transform": "transform", "-webkit-filter": "filter", "-webkit-clip-path": "clip-path",
	"contain-intrinsic-block-size": "contain-intrinsic-height", "block-size": "height", "inline-size": "width", "max-block-size": "max-height", "max-inline-size": "max-width",
	"margin-inline-start": "margin-left", "margin-block-start": "margin-top",
	"-webkit-padding-start": "padding-left", "-webkit-padding-end": "padding-right",
	"-webkit-padding-before": "padding-top", "-webkit-padding-after": "padding-bottom",
	"-webkit-margin-after": "margin-bottom",
	"-webkit-margin-start": "margin-left", "-webkit-margin-before": "margin-top",
	"margin-inline-end": "margin-right", "-webkit-margin-end": "margin-right", "min-inline-size": "min-width",
	"-webkit-justify-content": "justify-content", "-webkit-align-items": "align-items",
	"margin-block-end": "margin-bottom", "min-block-size": "min-height",
	"padding-inline-start": "padding-left", "padding-inline-end": "padding-right",
	"padding-block-start": "padding-top", "padding-block-end": "padding-bottom",
	"-webkit-logical-width": "width", "-webkit-min-logical-width": "min-width", "-webkit-max-logical-width": "max-width",
	"-webkit-logical-height": "height", "-webkit-min-logical-height": "min-height", "-webkit-max-logical-height": "max-height",
	"-webkit-box-sizing": "box-sizing", "-moz-box-sizing": "box-sizing", "-webkit-line-clamp": "line-clamp",
	"-webkit-flex-direction": "flex-direction", "-webkit-flex-flow": "flex-flow", "text-wrap-mode": "text-wrap",
	"-webkit-align-content": "align-content", "-webkit-align-self": "align-self", "-webkit-order": "order",
	"-webkit-flex-wrap": "flex-wrap", "-webkit-flex": "flex", "-webkit-flex-grow": "flex-grow",
	"-webkit-flex-shrink": "flex-shrink", "-webkit-flex-basis": "flex-basis", "supported-color-schemes": "color-scheme",
	"-webkit-backface-visibility": "backface-visibility", "-moz-backface-visibility": "backface-visibility",
	"-webkit-appearance": "appearance", "-moz-appearance": "appearance",
}

// longhands lists the read properties each name sets.
var longhands = map[string][]prop{
	"display": {pDisplay, pOldBox}, "content-visibility": {pContentVisibility},
	"opacity": {pOpacity, pOpacityWebkit}, "-webkit-opacity": {pOpacityWebkit}, "filter": {pFilter}, "zoom": {pZoom},
	"overflow": {pOverflowX, pOverflowY, pTallX, pTallY}, "overflow-x": {pOverflowX, pTallX}, "overflow-y": {pOverflowY, pTallY},
	"overflow-inline": {pOverflowX, pTallY}, "overflow-block": {pOverflowY, pTallX},
	"height": {pHeight}, "max-height": {pMaxHeight}, "width": {pWidth}, "max-width": {pMaxWidth},
	"position": {pPosition}, "left": {pLeft, pLeftRTL}, "top": {pTop}, "right": {pRight, pRightRTL}, "bottom": {pBottom},
	"inset-inline-start": {pLeft, pRightRTL}, "inset-inline-end": {pRight, pLeftRTL},
	"inset": {pTop, pRight, pBottom, pLeft, pRightRTL, pLeftRTL, pBlockStart, pBlockEnd}, "inset-inline": {pLeft, pRight, pRightRTL, pLeftRTL}, "inset-block": {pTop, pBottom, pBlockStart, pBlockEnd},
	"inset-block-start": {pTop, pBlockStart}, "inset-block-end": {pBottom, pBlockEnd},
	"text-indent": {pTextIndent}, "margin": {pMarginTop, pMarginRight, pMarginLeft, pMarginBottom}, "margin-left": {pMarginLeft},
	"margin-top": {pMarginTop}, "margin-inline": {pMarginLeft, pMarginRight}, "margin-right": {pMarginRight}, "margin-block": {pMarginTop, pMarginBottom},
	"transform": {pTransform, pTransformMoz}, "-moz-transform": {pTransformMoz}, "scale": {pScale}, "translate": {pTranslate}, "rotate": {pRotate},
	"transform-origin":           {pOriginX, pOriginY},
	"-webkit-transform-origin":   {pOriginXAlt, pOriginYAlt},
	"-moz-transform-origin":      {pOriginXAlt, pOriginYAlt},
	"-webkit-transform-origin-x": {pOriginXAlt},
	"-webkit-transform-origin-y": {pOriginYAlt},
	"clip":                       {pClip}, "clip-path": {pClipPath}, "mix-blend-mode": {pBlend},
	"mask": {pMask}, "mask-image": {pMask}, "-webkit-mask": {pMask}, "-webkit-mask-image": {pMask},
	"background": {pBgColour, pBgImage}, "background-color": {pBgColour}, "background-image": {pBgImage},
	"visibility": {pVisibility}, "font-size": {pFontSize}, "font": {pFontSize, pLineHeight, pFontFamily, pFontWeight, pFontStyle},
	"font-family": {pFontFamily}, "font-weight": {pFontWeight}, "font-style": {pFontStyle}, "text-transform": {pTextTransform},
	"line-height": {pLineHeight}, "letter-spacing": {pLetterSpacing}, "word-spacing": {pWordSpacing}, "tab-size": {pTabSize},
	"word-break": {pWordBreak}, "overflow-wrap": {pOverflowWrap}, "word-wrap": {pOverflowWrap}, "line-break": {pLineBreak},
	"-webkit-text-security": {pSecurity}, "text-security": {pSecurity},
	"min-height": {pMinHeight}, "margin-bottom": {pMarginBottom},
	"padding": {pPadTop, pPadRight, pPadBottom, pPadLeft}, "padding-inline": {pPadLeft, pPadRight}, "padding-block": {pPadTop, pPadBottom}, "padding-top": {pPadTop}, "padding-right": {pPadRight},
	"padding-bottom": {pPadBottom}, "padding-left": {pPadLeft}, "box-sizing": {pBoxSizing}, "float": {pFloat}, "clear": {pClear},
	"columns": {pColumns, pColumnWide}, "column-count": {pColumns}, "column-width": {pColumns, pColumnWide},
	"-webkit-columns": {pColumns, pColumnWide}, "-webkit-column-count": {pColumns}, "-webkit-column-width": {pColumns, pColumnWide},
	"grid": {pGridColumns, pGridAreas}, "grid-template": {pGridColumns, pGridAreas}, "grid-template-columns": {pGridColumns},
	"grid-auto-flow": {pGridFlow}, "grid-auto-columns": {pGridAuto}, "grid-template-rows": {pGridRows}, "grid-auto-rows": {pGridMore}, "grid-template-areas": {pGridAreas},
	"column-height": {pColumnHeight}, "orphans": {pKeepLines}, "widows": {pKeepLines},
	"break-before": {pBreakBefore}, "break-after": {pBreakAfter}, "break-inside": {pBreakInside},
	"page-break-before": {pBreakBefore}, "page-break-after": {pBreakAfter}, "page-break-inside": {pBreakInside},
	"-webkit-column-break-before": {pBreakBefore}, "-webkit-column-break-after": {pBreakAfter}, "-webkit-column-break-inside": {pBreakInside},
	"contain-intrinsic-size": {pIntrinsic}, "contain-intrinsic-height": {pIntrinsic}, "-webkit-box-orient": {pOrient},
	"flex-direction": {pFlexDirection}, "flex-flow": {pFlexDirection, pFlexWrap}, "flex-wrap": {pFlexWrap}, "contain": {pContain},
	"flex": {pGrow, pShrink, pBasis}, "flex-grow": {pGrow}, "flex-shrink": {pShrink}, "flex-basis": {pBasis},
	"line-clamp": {pLineClamp}, "backface-visibility": {pBackface}, "text-wrap": {pTextWrap},
	"min-width": {pMinWidth}, "justify-content": {pJustify}, "align-items": {pAlignItems},
	"text-align": {pTextAlign}, "text-align-last": {pLastLine}, "direction": {pDirection}, "color-scheme": {pScheme}, "caption-side": {pCaptionSide},
	"table-layout":        {pTableLayout},
	"list-style":          {pListStyleType, pListStylePosition},
	"list-style-type":     {pListStyleType},
	"list-style-position": {pListStylePosition},
	"appearance":          {pAppearance},
	"align-content":       {pAlignContent}, "align-self": {pAlignSelf}, "place-content": {pAlignContent, pJustify},
	"place-items": {pAlignItems, pJustifyItems}, "justify-items": {pJustifyItems}, "place-self": {pAlignSelf, pJustifySelf}, "justify-self": {pJustifySelf}, "order": {pOrder},
	"gap": {pGapY, pGapX}, "grid-gap": {pGapY, pGapX}, "row-gap": {pGapY}, "grid-row-gap": {pGapY},
	"column-gap": {pGapX}, "grid-column-gap": {pGapX},
	"grid-area": {pPlace, pGridStart, pGridEnd, pGridRow},
	"grid-row":  {pPlace, pGridRow}, "grid-row-start": {pPlace, pGridRow}, "grid-row-end": {pPlace, pGridRow},
	"grid-column": {pPlace, pGridStart, pGridEnd}, "grid-column-start": {pPlace, pGridStart}, "grid-column-end": {pPlace, pGridEnd},
	"vertical-align": {pVAlign}, "color": {pColour}, "-webkit-text-fill-color": {pFill}, "white-space": {pWhiteSpace},
}

// longColumns are the names that set one part of columns.
var longColumns = words("column-count column-width -webkit-column-count -webkit-column-width")

func words(list string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(list) {
		m[w] = true
	}
	return m
}

var alignWords = words("normal stretch center start end flex-start flex-end self-start self-end left right " +
	"baseline first last space-between space-around space-evenly safe unsafe")

// plainWords are the values of the properties that take only words.
var plainWords = map[string]map[string]bool{
	"box-sizing":          words("border-box content-box"),
	"float":               words("left right none inline-start inline-end"),
	"clear":               words("left right none both inline-start inline-end"),
	"-webkit-box-orient":  words("horizontal vertical inline-axis block-axis"),
	"backface-visibility": words("visible hidden"),
	"flex-direction":      words("row row-reverse column column-reverse"),
	"flex-flow":           words("row row-reverse column column-reverse wrap nowrap wrap-reverse"),
	"contain":             words("none strict content size inline-size layout style paint"),
	"vertical-align":      words("baseline sub super text-top text-bottom top middle bottom"),
	"text-wrap":           words("wrap nowrap balance pretty stable"),
	"direction":           words("ltr rtl"),
	"caption-side":        words("top bottom block-start block-end"),
	"table-layout":        words("auto fixed"),
	"text-align": words("left right center start end justify " +
		"-webkit-left -webkit-right -webkit-center -moz-left -moz-right -moz-center"),
	"text-align-last": words("auto left right center start end justify match-parent"),
	"flex-wrap":       words("wrap nowrap wrap-reverse"),
	"justify-content": alignWords,
	"align-items":     alignWords,
	"align-content":   alignWords,
	"align-self":      words("auto " + strings.Join(slices.Collect(maps.Keys(alignWords)), " ")),
	"place-content":   alignWords,
	"place-items":     words("legacy " + strings.Join(slices.Collect(maps.Keys(alignWords)), " ")),
	"place-self":      words("auto " + strings.Join(slices.Collect(maps.Keys(alignWords)), " ")),
	"justify-self":    words("auto " + strings.Join(slices.Collect(maps.Keys(alignWords)), " ")),
	"justify-items":   words("legacy " + strings.Join(slices.Collect(maps.Keys(alignWords)), " ")),
}

var (
	globalWords  = words("inherit initial unset revert revert-layer revert-rule")
	displayWords = words("none block inline inline-block flex inline-flex grid inline-grid table inline-table " +
		"table-row table-cell table-row-group table-header-group table-footer-group table-column " +
		"table-column-group table-caption list-item contents flow-root flow ruby ruby-base ruby-text " +
		"ruby-base-container ruby-text-container math")
	// Display values that browsers disagree on. They do not override an earlier display:none.
	someDisplayWords = words("ruby ruby-base ruby-text ruby-base-container ruby-text-container math")
	overflowWords    = words("visible hidden clip scroll auto overlay")
	sizeWords        = words("auto none min-content max-content fit-content stretch intrinsic min-intrinsic " +
		"-webkit-fill-available -moz-available -webkit-min-content -webkit-max-content -webkit-fit-content " +
		"-moz-min-content -moz-max-content -moz-fit-content")
	// Size keywords that browsers disagree on. Treated as unknown so they cannot override height:0.
	someSizeWords = words("stretch intrinsic min-intrinsic " +
		"-webkit-fill-available -moz-available -webkit-min-content -webkit-max-content -webkit-fit-content " +
		"-moz-min-content -moz-max-content -moz-fit-content")
	fontSizeWords = map[string]float64{
		"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18, "x-large": 24,
		"xx-large": 32, "xxx-large": 48, "-webkit-xxx-large": 48,
	}
	fontLeadWords = words("normal italic oblique bold bolder lighter small-caps ultra-condensed " +
		"extra-condensed condensed semi-condensed semi-expanded expanded extra-expanded ultra-expanded")
	systemFonts = words("caption icon menu message-box small-caption status-bar")
	boxWords    = words("border-box padding-box content-box margin-box fill-box stroke-box view-box text")
	blendWords  = words("normal multiply screen overlay darken lighten color-dodge color-burn hard-light " +
		"soft-light difference exclusion hue saturation color luminosity plus-darker plus-lighter")
	// The images some browser knows. No browser of today reads the -ms- and -o- ones.
	imageFuncs = words("url linear-gradient radial-gradient conic-gradient repeating-linear-gradient " +
		"repeating-radial-gradient repeating-conic-gradient image image-set cross-fade paint -moz-element " +
		"-webkit-image-set -webkit-cross-fade -webkit-gradient -webkit-linear-gradient -webkit-radial-gradient " +
		"-webkit-repeating-linear-gradient -webkit-repeating-radial-gradient -moz-linear-gradient " +
		"-moz-radial-gradient -moz-repeating-linear-gradient -moz-repeating-radial-gradient")
)

// parseDecls reads the declarations of a rule body or a style attribute that went through
// stripComments. A rule written inside the body is added to nested when that is not nil.
func parseDecls(body string, nested *[]nestedRule) []decl {
	var out []decl
	start := 0
	held := false // the declaration at start goes on after a block
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '"', '\'':
			i = skipString(body, i) - 1
		case '\\':
			i++
		case '(', '[':
			i = blockEnd(body, i)
		case '{':
			end := blockEnd(body, i)
			held = held || holdsBlocks(body[start:i], nested != nil)
			if held || (nested != nil && oneBlock(body[start:i], body[min(end+1, len(body)):])) {
				i = end
				continue
			}
			if nested != nil {
				*nested = append(*nested, nestedRule{body[start:i], body[i+1 : end]})
			}
			i, start = end, end+1
		case ';':
			out = appendDecl(out, body[start:i])
			start, held = i+1, false
		}
	}
	if start < len(body) {
		out = appendDecl(out, closed(body[start:]))
	}
	return out
}

// closed is v with the brackets and the string that are still open at its end closed, as a
// browser does where a style ends.
func closed(v string) string {
	var open []byte
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '"', '\'':
			end := skipString(v, i)
			if end == len(v) && skipString(v+string(c), i) > end { // the added quote is part of it
				if rest := strings.TrimRight(v, `\`); (len(v)-len(rest))%2 == 1 {
					v = v[:len(v)-1] // at the end it takes nothing
				}
				v += string(c)
				end = len(v)
			}
			i = end - 1
		case '\\':
			i++
		case '(':
			open = append(open, ')')
		case '[':
			open = append(open, ']')
		case ')', ']':
			if len(open) > 0 && open[len(open)-1] == c {
				open = open[:len(open)-1]
			}
		}
	}
	slices.Reverse(open)
	return v + string(open)
}

// holdsBlocks is true when the text before a block starts a declaration that only a
// semicolon ends. In a rule that is a custom property, or what starts with a function. A
// style attribute has no rules, so there it is all but an at-rule.
func holdsBlocks(before string, inRule bool) bool {
	before = strings.TrimLeft(before, cssSpaces+commentMark)
	if !inRule {
		return before == "" || before[0] != '@' || !startsName(before[1:])
	}
	name, rest := cssName(before)
	if inner, ok := strings.CutPrefix(rest, "("); ok && startsName(before) {
		inner = strings.TrimLeft(inner, cssSpaces+commentMark)
		return asciiLower(name) != "url" || inner == "" || inner[0] == '"' || inner[0] == '\''
	}
	return strings.HasPrefix(name, "--") && strings.HasPrefix(strings.TrimLeft(rest, cssSpaces+commentMark), ":")
}

// oneBlock is true when the block between before and after is the whole value of a
// declaration, and not the body of a rule.
func oneBlock(before, after string) bool {
	name, rest := cssName(strings.TrimLeft(before, cssSpaces+commentMark))
	after = strings.TrimLeft(after, cssSpaces+commentMark)
	return name != "" && strings.Trim(rest, cssSpaces+commentMark) == ":" && (after == "" || after[0] == ';' || after[0] == '!')
}

// importance takes "!important" off a value. ok is false when something else follows the "!".
func importance(val string) (rest string, important, ok bool) {
	if bang := strings.LastIndexByte(val, '!'); bang >= 0 {
		if asciiLower(cssTrim(unescape(val[bang+1:]))) == "important" {
			return val[:bang], true, true
		} else if !strings.ContainsAny(val, `"'`) {
			return "", false, false
		}
	}
	return val, false, true
}

// offsetDecl adds what offset or offset-path says of the path of a box. Where on a path the box
// is drawn is not worked out, so all that is kept is whether there can be one.
func offsetDecl(out []decl, name, val string) []decl {
	val, important, ok := importance(val)
	val = asciiLower(strings.Join(cssFields(unescape(val)), " "))
	if !ok || val == "" || notValid(val) {
		return out
	}
	if val == "auto" || val == "normal" {
		if name == "offset-path" {
			return out // not a value of it, so an earlier one holds
		}
		val = "none"
	}
	if isOpaque(val) {
		val = opaqueValue
	}
	return append(out, decl{p: pOffsetPath, v: val, important: important})
}

// maxValue is how many bytes of a size are worked out. The value of a style is read for many of
// the elements below it, so the work has to be bounded. No message in use comes near it.
const maxValue = 1000

// appendDecl adds the declaration in chunk when it sets a read property to a valid value.
// An invalid declaration is dropped, as in a browser, so it does not replace an earlier one.
// A valid value that is too long to work out is one whose result is not known here, and the
// message counts as not read in full.
func appendDecl(out []decl, chunk string) []decl {
	n := len(out)
	out = readDecl(out, chunk)
	if len(chunk) <= maxValue || !slices.ContainsFunc(out[n:], decl.tooLong) {
		return out
	}
	name, val := cssName(cssTrim(spaced(chunk)))
	_, important, _ := importance(val)
	if val = unknownValue; important {
		val += "!important"
	}
	return append(readDecl(out[:n], name+":"+val), decl{p: pWider, v: notRead})
}

// unknownValue is how a message itself writes a value that is not known here. notRead stands
// for a value that was not worked out: see define.
const (
	unknownValue = "env(x)"
	notRead      = "not read"
)

// tooLong is true for a size over maxValue. Names are only compared, and a background can hold a
// whole picture.
func (d decl) tooLong() bool {
	switch d.p {
	case pName, pMotion, pPace, pBgImage, pBgColour:
		return false
	}
	return len(d.v) > maxValue
}

// readDecl is appendDecl for a value of any length.
func readDecl(out []decl, chunk string) []decl {
	name, val := cssName(cssTrim(spaced(chunk)))
	if val = cssTrim(val); val == "" || val[0] != ':' {
		return out
	}
	val = cssTrim(val[1:])
	if strings.HasPrefix(name, "--") {
		if !plainMore(val) {
			out = append(out, decl{p: pName, v: name})
		}
		line, space := spaceWords(val)
		if line {
			out = append(out, decl{p: pName, v: "line " + name})
		}
		if space {
			out = append(out, decl{p: pName, v: "space " + name})
		}
		return out
	}
	name = asciiLower(name)
	log := logicalAxis(name)
	old := name == "-ms-transform" || name == "-o-transform"
	if to, ok := aliases[name]; ok {
		name = to
	}
	props, ok := longhands[name]
	if !ok {
		if v := oddDecl(name, val); v != "" {
			p := pOdd // each has its own, so that one does not take the place of another
			if name == "aspect-ratio" {
				p = pOddShape
			} else if strings.Contains(name, "border") {
				p = pOddLine
			}
			out = append(out, decl{p: p, v: v})
		}
		if strings.HasSuffix(name, "writing-mode") {
			if wm, _, ok := plainValue(val); ok {
				switch wm {
				case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
					out = append(out, decl{p: pTurned, v: wm})
				default:
					if globalWords[wm] {
						out = append(out, decl{p: pTurned, v: wm})
					} else if v := oddDecl(name, val); v != "" {
						out = append(out, decl{p: pTurned, v: v})
					}
				}
			}
		}
		if strings.HasSuffix(name, "animation") || strings.HasSuffix(name, "animation-name") {
			out = append(out, decl{p: pMotion, v: spaced(val)})
		} else if strings.Contains(name, "animation-") {
			if isOpaque(val) && (strings.HasSuffix(name, "function") || strings.HasSuffix(name, "composition")) {
				val = oddPace
			}
			out = append(out, decl{p: pPace, v: spaced(val)})
		}
		if v := widerDecl(name, val); v != "" {
			out = append(out, decl{p: pWider, v: v})
		}
		above, below := edgeDecl(name, val)
		if above != "" {
			out = append(out, decl{p: pEdge, v: above})
		}
		if below != "" {
			out = append(out, decl{p: pEdgeLow, v: below})
		}
		switch name {
		case "offset", "offset-path":
			return offsetDecl(out, name, val)
		case "aspect-ratio":
			return shapeDecl(out, val)
		case "all":
			return resetDecls(out, val)
		}
		return lineDecls(out, name, val)
	}
	if v := widerDecl(name, val); v != "" && (name == "text-transform" || name == "white-space" || props[0] == pColumns || props[0] == pListStyleType || props[0] == pListStylePosition) {
		out = append(out, decl{p: pWider, v: v})
	}
	val, important, ok := importance(val)
	if !ok {
		return out
	}
	raw := val
	val = asciiLower(strings.Join(cssFields(unescape(val)), " "))
	quirk := false
	doubt := false
	add := func(p prop, v string) {
		out = append(out, decl{p: p, v: v, important: important, quirk: quirk, old: old, doubt: doubt, log: log})
	}
	trailingEsc := name == "font" && hasTrailingEscape(raw) && strings.HasSuffix(val, "\uFFFD") &&
		!strings.Contains(val[:len(val)-len("\uFFFD")], "\uFFFD")
	if val == "" || (notValid(val) && !trailingEsc) {
		if val != "" && (name == "font-family" || name == "font") {
			add(pFontFamily, opaqueValue) // the name of a font can be written with any escape
		}
		return out
	}
	if hasFunc(val, "-moz-calc") {
		return out // refused by all browsers, so an earlier valid declaration holds
	}
	webkitCalc := hasFunc(val, "-webkit-calc")
	// sized takes a length. A number without a unit is a length in px only in a mail app
	// that reads the message the way old pages are read, so it is marked as a quirk.
	sized := func(w string) (string, bool) {
		if validLength(w) {
			return w, true
		}
		if l, ok := evalLength(w, lenCtx{16, 100, 16, nil}); ok && l.unitless && !strings.Contains(w, "(") {
			quirk = true
			return w + "px", true
		}
		return "", false
	}
	if name == "overflow-inline" || name == "overflow-block" {
		old = val != "hidden" && val != "clip" // only some browsers read these, so they do not make a box show more
	}
	switch {
	case name != "vertical-align":
	case val == "initial", val == "unset", isZero(val):
		val = "baseline"
	case validLength(val) && !isOpaque(val): // so far above it
		add(pVAlign, val)
		return out
	}
	if longColumns[name] && (val == "auto" || globalWords[val] && val != "inherit") {
		return out // the other part can still make columns
	}
	if isOpaque(val) || globalWords[val] {
		if (props[0] == pBgColour || props[0] == pBgImage) && (webkitCalc || hasDoubtImage(val)) {
			doubt = true
		}
		if isOpaque(val) {
			val = opaqueValue
			switch {
			case strings.HasPrefix(name, "margin"):
				val = varMargin(raw)
			case name == "white-space" || name == "text-wrap":
				val = varSpace(cssTrim(raw))
			}
		}
		for _, p := range props {
			add(p, val)
		}
		return out
	}
	f := cssWords(val, "")
	switch name {
	case "display":
		if validDisplay(f) {
			if slices.ContainsFunc(f, func(w string) bool { return someDisplayWords[w] }) {
				add(pOdd, "odd")
			} else {
				add(pDisplay, val)
			}
			add(pOldBox, "")
		} else {
			add(pOdd, "odd")
			switch val {
			case "-webkit-box":
				add(pOldBox, oldBox)
			case "-webkit-inline-box":
				add(pOldBox, oldInline)
			}
		}
	case "visibility":
		if val == "visible" || val == "hidden" || val == "collapse" {
			add(pVisibility, val)
		}
	case "content-visibility":
		if val == "visible" || val == "auto" || val == "hidden" {
			add(pContentVisibility, val)
		}
	case "opacity", "-webkit-opacity", "zoom":
		v, ok := evalLength(val, lenCtx{16, 1, 16, nil})
		// A negative opacity is valid and counts as 0. A negative zoom is not valid.
		if (ok && isShare(val) && (v.v >= 0 || name != "zoom")) || (name == "zoom" && val == "normal") {
			for _, p := range props {
				add(p, val)
			}
		}
	case "filter":
		// Only old mail apps know alpha() and progid. They count when they hide the text, and do
		// not take back what another filter hides.
		old := strings.HasPrefix(val, "alpha(") || strings.HasPrefix(val, "progid:")
		if val == "none" || validFuncs(val, false) || old && filterHides(val) {
			add(pFilter, val)
		}
	case "overflow":
		if len(f) >= 1 && len(f) <= 2 && overflowWords[f[0]] && overflowWords[f[len(f)-1]] {
			for i, p := range props {
				add(p, f[i%2*(len(f)-1)])
			}
		}
	case "overflow-x", "overflow-y", "overflow-inline", "overflow-block":
		if overflowWords[val] {
			add(props[0], val)
			add(props[1], val)
		}
	case "grid-auto-flow":
		if flow := ""; !slices.ContainsFunc(f, func(w string) bool { return w != "row" && w != "column" && w != "dense" }) {
			if slices.Contains(f, "column") {
				flow = "column"
			}
			add(pGridFlow, flow)
		}
	case "grid-template-areas":
		switch val {
		case "none", "initial", "unset", "revert", "revert-layer":
			val = ""
		}
		add(pGridAreas, val)
	case "grid-auto-columns":
		add(pGridAuto, strings.Join(f[:min(len(f), 2)], " ")) // no more are read
	case "grid-template-rows", "grid-auto-rows":
		switch val {
		case "auto", "none", "initial", "unset", "revert", "revert-layer":
			add(props[0], "")
		default:
			if name == "grid-auto-rows" && strings.Contains(val, "repeat(") {
				break // not a value of it
			}
			add(props[0], val)
		}
	case "columns", "column-count", "column-width", "-webkit-columns", "-webkit-column-count", "-webkit-column-width",
		"grid", "grid-template", "grid-template-columns":
		if props[0] == pColumns && !strings.HasSuffix(name, "count") {
			wide := ""
			if val != "auto" && val != "initial" && val != "unset" && (name != "columns" && name != "-webkit-columns" || columnCount(val) == 0) {
				wide = severalColumns
			}
			add(pColumnWide, wide)
		}
		// A value that is not read closely counts as several columns.
		if name == "grid" || name == "grid-template" {
			add(pGridTracks, "") // a list from before does not count
			if strings.ContainsAny(val, "\"'") {
				add(pGridAreas, val)
			} else {
				add(pGridAreas, "")
			}
			// Rows from before do not count either when it names none.
			if rows, _, _ := strings.Cut(val, "/"); cssTrim(rows) == "auto" || cssTrim(rows) == "none" {
				if add(pGridRows, ""); name == "grid" {
					add(pGridMore, "")
				}
			}
		}
		switch p := props[0]; {
		case val == "auto", val == "none", val == "initial", val == "unset", val == "auto auto" && p != pGridColumns:
			add(p, "")
			if p == pGridColumns {
				add(pGridTracks, "")
			}
		case p == pColumns && (val == "1" || val == "1 auto" || val == "auto 1"):
			add(p, oneColumn)
		case p == pColumns && !strings.HasSuffix(name, "width") && columnCount(val) > 0:
			add(p, val)
		case p == pGridColumns && name == "grid-template-columns" && len(f) == 1 && !strings.Contains(val, "repeat("):
			add(p, "")
			add(pGridTracks, val)
		default:
			add(p, severalColumns)
			if p == pGridColumns {
				_, tracks, ok := strings.Cut(val, "/")
				if name == "grid-template-columns" {
					tracks = val
				} else if !ok || strings.Contains(val, "auto-flow") {
					tracks = ""
				}
				add(pGridTracks, cssTrim(tracks))
			}
		}
	case "column-height":
		if val != "auto" {
			val = opaqueValue
		}
		add(pColumnHeight, val)
	case "orphans", "widows":
		if n, err := strconv.Atoi(val); err == nil && n > 2 {
			add(pKeepLines, val)
		}
	case "break-before", "break-after", "break-inside", "page-break-before", "page-break-after", "page-break-inside",
		"-webkit-column-break-before", "-webkit-column-break-after", "-webkit-column-break-inside":
		add(props[0], breakDecl(name, val))
	case "contain-intrinsic-size", "contain-intrinsic-height":
		size := ""
		for i, w := range f {
			if w != "auto" && w != "none" && (!validLength(w) || belowZero(w) || strings.Contains(w, "%")) || i > 3 {
				return out
			}
			if w != "auto" {
				size = w // the last one is the height
			}
		}
		if size != "" {
			add(pIntrinsic, size)
		}
	case "clear", "-webkit-box-orient", "box-sizing", "float", "backface-visibility", "flex-direction", "flex-flow", "contain", "text-wrap",
		"direction", "text-align", "text-align-last", "vertical-align", "justify-content", "align-items", "flex-wrap",
		"align-content", "align-self", "place-content", "place-items", "place-self", "justify-self", "justify-items":
		for _, w := range f {
			if !plainWords[name][w] {
				return out
			}
		}
		for _, p := range props {
			add(p, val)
		}
	case "flex", "flex-grow", "flex-shrink", "flex-basis":
		flex := flexDecl(name, f)
		for i, p := range []prop{pGrow, pShrink, pBasis} {
			if slices.Contains(props, p) {
				add(p, flex[i])
			}
		}
	case "order":
		_, whole := wholeNumber(val)
		if l, ok := evalLength(val, lenCtx{16, 100, 16, nil}); whole || ok && l.unitless && strings.Contains(val, "(") {
			add(pOrder, val)
		}
	case "grid-area", "grid-row", "grid-row-start", "grid-row-end", "grid-column", "grid-column-start", "grid-column-end":
		add(pPlace, val)
		if !firstPlace(name, val) {
			add(pFar, "1")
		}
		at := strings.Split(val, "/")
		if name == "grid-area" { // the lines are for a row, a column, a row and a column
			if at = append(at, "", "", ""); len(at) == 4 { // the name of a part of the grid
				at[1] = at[0]
			}
			at = []string{at[1], at[3]}
		}
		for i, p := range props[1:] {
			switch {
			case p == pGridRow && val == "auto":
				add(p, "")
			case p == pGridRow:
				add(p, val)
			case i < len(at):
				add(p, cssTrim(at[i]))
			default:
				add(p, "")
			}
		}
	case "gap", "grid-gap", "row-gap", "grid-row-gap", "column-gap", "grid-column-gap":
		for i, w := range f {
			if w != "normal" && (!validLength(w) || belowZero(w)) || i >= len(props) {
				return out
			}
		}
		for i, p := range props {
			add(p, f[min(i, len(f)-1)])
		}
	case "color-scheme":
		add(pScheme, val)
	case "caption-side":
		if plainWords["caption-side"][val] {
			add(pCaptionSide, val)
		}
	case "table-layout":
		if plainWords["table-layout"][val] {
			add(pTableLayout, val)
		}
	case "list-style-position":
		if val == "inside" || val == "outside" {
			add(pListStylePosition, val)
		}
	case "list-style-type":
		if lt, ok := parseListStyleType(raw); ok {
			add(pListStyleType, lt)
		}
	case "list-style":
		if lt, lp, ok := parseListStyle(raw); ok {
			add(pListStyleType, lt)
			add(pListStylePosition, lp)
		}
	case "appearance":
		add(pAppearance, val)
	case "line-clamp":
		first, _, _ := strings.Cut(val, " ")
		if lines, ok := wholeNumber(first); ok && lines > 0 {
			add(pLineClamp, first+"px") // a number of lines, kept as a size
		} else if val == "none" {
			add(pLineClamp, val)
		}
	case "height", "max-height", "min-height", "width", "max-width", "min-width":
		most := strings.HasPrefix(name, "max-")
		if strings.HasPrefix(val, "fit-content(") {
			list, ok := funcList(val)
			if !ok || len(list) != 1 || list[0].name != "fit-content" {
				return out
			}
			arg := cssTrim(list[0].args)
			if arg == "" || !validLength(arg) || belowZero(arg) {
				return out
			}
			doubt = true
			add(props[0], opaqueValue)
		} else if someSizeWords[val] && (val != "none" || most) && (val != "auto" || !most) {
			doubt = true
			add(props[0], val)
		} else if sizeWords[val] && (val != "none" || most) && (val != "auto" || !most) {
			add(props[0], val)
		} else if v, ok := sized(val); ok && !belowZero(val) {
			add(props[0], v)
		}
	case "position":
		switch val {
		case "static", "relative", "absolute", "fixed", "sticky", "-webkit-sticky":
			add(pPosition, val)
		}
	case "padding-top", "padding-right", "padding-bottom", "padding-left":
		if v, ok := sized(val); ok && !belowZero(val) {
			add(props[0], v)
		}
	case "left", "top", "right", "bottom", "inset-inline-start", "inset-inline-end", "inset-block-start", "inset-block-end", "margin-left", "margin-right", "margin-top", "margin-bottom":
		v, ok := val, val == "auto"
		if !ok {
			v, ok = sized(val)
		}
		for i := 0; ok && i < len(props); i++ {
			add(props[i], v)
		}
	case "inset", "margin", "padding":
		if len(f) < 1 || len(f) > 4 {
			return out
		}
		for i, w := range f {
			if w == "auto" && name != "padding" {
				continue
			}
			v, ok := sized(w)
			if !ok || (quirk && name == "inset") || (name == "padding" && belowZero(w)) {
				return out
			}
			f[i] = v
		}
		// The four sides are top, right, bottom and left. A missing side copies its opposite.
		side := [4]string{f[0], f[0], f[0], f[0]}
		if len(f) > 1 {
			side[1], side[3] = f[1], f[1]
		}
		if len(f) > 2 {
			side[2] = f[2]
		}
		if len(f) > 3 {
			side[3] = f[3]
		}
		if name == "margin" {
			add(pMarginTop, side[0])
			add(pMarginRight, side[1])
			add(pMarginLeft, side[3])
			add(pMarginBottom, side[2])
			return out
		}
		for i, p := range props[:4] {
			add(p, side[i])
		}
		if name == "inset" { // these two are right and left
			add(pRightRTL, side[1])
			add(pLeftRTL, side[3])
			add(pBlockStart, "auto") // left and right say it all
			add(pBlockEnd, "auto")
		}
	case "inset-inline", "inset-block", "margin-inline", "margin-block", "padding-inline", "padding-block":
		if len(f) < 1 || len(f) > 2 {
			return out
		}
		for _, w := range f {
			if pad := props[0] == pPadLeft || props[0] == pPadTop; !validLength(w) && (w != "auto" || pad) || pad && belowZero(w) {
				return out
			}
		}
		for i, p := range props {
			add(p, f[i%2*(len(f)-1)])
		}
	case "text-indent":
		size := ""
		var hanging, eachLine bool
		for _, w := range f {
			switch {
			case w == "hanging":
				if hanging {
					return out
				}
				hanging = true
			case w == "each-line":
				if eachLine {
					return out
				}
				eachLine = true
			case size == "":
				v, ok := sized(w)
				if !ok {
					return out
				}
				size = v
			default:
				return out
			}
		}
		if size != "" {
			add(pTextIndent, size)
		}
	case "transform", "-moz-transform":
		switch known := validFuncs(val, true); {
		case old && known:
			add(pTransform, val+oldTransform) // most browsers leave it out: see plainMove
		case !old && (known || val == "none"):
			for _, p := range props {
				add(p, val)
			}
		}
	case "transform-origin", "-webkit-transform-origin", "-moz-transform-origin":
		if ox, oy, ok := parseTransformOrigin(f); ok {
			add(props[0], ox)
			add(props[1], oy)
			if name[0] == '-' {
				add(pOdd, "odd")
			}
		}
	case "-webkit-transform-origin-x", "-webkit-transform-origin-y":
		if len(f) == 1 {
			axisY := strings.HasSuffix(name, "-y")
			if v, ok := originCoord(f[0], axisY); ok {
				add(props[0], v)
				add(pOdd, "odd")
			}
		}
	case "scale", "translate":
		ok := len(f) >= 1 && len(f) <= 3
		for i, w := range f {
			if name == "translate" {
				if i == 2 {
					ok = ok && validArg('l', w)
				} else {
					ok = ok && validLength(w)
				}
			} else {
				ok = ok && isShare(w)
			}
		}
		if ok || val == "none" {
			add(props[0], val)
		}
	case "rotate":
		if validRotate(f) {
			add(pRotate, val)
		}
	case "clip":
		if val == "auto" {
			add(pClip, val)
			return out
		}
		list, ok := funcList(val)
		if !ok || len(list) != 1 || list[0].name != "rect" {
			return out
		}
		commas, ok := commaList(list[0].args)
		sides := cssWords(list[0].args, ",")
		if !ok || len(sides) != 4 || len(commas) != 1 && len(commas) != 4 {
			return out
		}
		for i, w := range sides {
			v, ok := sized(w)
			if w != "auto" && (!ok || !validArg('l', v)) {
				return out
			}
			if ok {
				sides[i] = v
			}
		}
		add(pClip, "rect("+strings.Join(sides, " ")+")")
	case "clip-path":
		if val == "none" || validClipPath(f) {
			add(pClipPath, val)
		}
	case "font-size":
		if validFontSize(val) {
			add(pFontSize, val)
		} else if v, ok := sized(val); ok && quirk && !belowZero(val) {
			add(pFontSize, v)
		}
	case "letter-spacing":
		if val == "normal" {
			add(pLetterSpacing, val)
		} else if v, ok := sized(val); ok {
			add(pLetterSpacing, v)
		}
	case "word-spacing":
		switch {
		case val == "normal":
			add(pWordSpacing, val)
		case strings.Contains(val, "%"):
			add(pWordSpacing, opaqueValue)
		default:
			if v, ok := sized(val); ok {
				add(pWordSpacing, v)
			} else {
				add(pWordSpacing, opaqueValue)
			}
		}
	case "word-break":
		switch val {
		case "normal", "break-all", "break-word", "keep-all", "initial", "inherit", "unset", "revert", "revert-layer":
			add(pWordBreak, val)
		}
	case "overflow-wrap", "word-wrap":
		switch val {
		case "normal", "break-word", "anywhere", "initial", "inherit", "unset", "revert", "revert-layer":
			add(pOverflowWrap, val)
		}
	case "line-break":
		switch val {
		case "auto", "loose", "normal", "strict", "anywhere", "initial", "inherit", "unset", "revert", "revert-layer":
			add(pLineBreak, val)
		}
	case "tab-size":
		switch {
		case strings.Contains(val, "%"):
			add(pTabSize, opaqueValue)
		default:
			if l, ok := evalLength(val, lenCtx{16, 100, 16, nil}); ok && l.unitless && l.v >= 0 && !strings.Contains(val, "(") {
				add(pTabSize, val)
			} else if v, ok := sized(val); ok && !belowZero(val) && !quirk {
				add(pTabSize, v)
			} else {
				add(pTabSize, opaqueValue)
			}
		}
	case "-webkit-text-security", "text-security":
		switch val {
		case "none", "disc", "circle", "square":
			add(pSecurity, val)
		}
	case "font":
		// A browser takes "12px / 0" and "12px/0" as the same.
		val = strings.ReplaceAll(strings.ReplaceAll(val, " /", "/"), "/ ", "/")
		f = cssWords(val, "")
		if size, line, at, ok := fontShorthand(f); ok {
			// The words before the size say how heavy and how slanted the letters are, and
			// the ones after it name the fonts. Which font a system font is, is not known.
			family, weight, style := opaqueValue, "normal", "normal"
			if at >= 0 {
				if family = strings.Join(f[at+1:], " "); trailingEsc {
					family = opaqueValue
				} else if !validFontFamily(family) {
					return out
				}
			}
			var said [4]int // how often it says a slant, a weight, small capitals and a width
			lead := max(at, 0)
			for i, w := range f[:max(at, 0)] {
				switch leans, sure := slant(w); {
				case w == "normal":
				case i > 0 && f[i-1] == "oblique" && leans:
					if lead--; !sure {
						size, line, family = opaqueValue, opaqueValue, opaqueValue
					}
				case w == "italic" || w == "oblique":
					style, said[0] = w, said[0]+1
				case validFontWeight(w):
					weight, said[1] = w, said[1]+1
				case w == "small-caps":
					family, said[2] = opaqueValue, said[2]+1
				default:
					family, said[3] = opaqueValue, said[3]+1 // narrower or wider letters
				}
			}
			if lead > 4 || slices.Max(said[:]) > 1 {
				return out // a browser takes each of them once
			}
			add(pFontSize, size)
			add(pLineHeight, line)
			add(pFontFamily, family)
			add(pFontWeight, weight)
			add(pFontStyle, style)
		}
	case "font-family":
		if validFontFamily(val) {
			add(pFontFamily, val)
		}
	case "text-transform":
		add(pTextTransform, val)
	case "font-weight":
		if validFontWeight(val) {
			add(pFontWeight, val)
		}
	case "font-style":
		ok := len(f) == 1 && (val == "normal" || val == "italic" || val == "oblique")
		if len(f) == 2 && f[0] == "oblique" {
			leans, _ := slant(f[1])
			ok = leans || strings.Contains(f[1], "(")
		}
		if ok {
			add(pFontStyle, f[0])
		}
	case "line-height":
		if validLineHeight(val) {
			add(pLineHeight, val)
		}
	case "mix-blend-mode":
		if blendWords[val] {
			add(pBlend, val)
		}
	case "mask", "mask-image", "-webkit-mask", "-webkit-mask-image":
		if val == "none" {
			add(pMask, "none")
		} else {
			add(pMask, "mask")
		}
	case "color", "-webkit-text-fill-color", "background-color":
		switch _, kind := parseColour(val); kind {
		case colourBad:
			// Old pages may leave out the # of a colour.
			if name != "-webkit-text-fill-color" && hashless(val) {
				quirk = true
				add(props[0], "#"+val)
			}
		case colourOpaque:
			add(props[0], opaqueValue)
		default:
			add(props[0], val)
		}
	case "background-image":
		image, drawn, flat := false, false, ""
		for i, layer := range splitTop(val, isComma) {
			layer = cssTrim(layer)
			if layer != "none" {
				rest, ok, layerDoubt := readImage(layer, false)
				if !ok || rest != "" {
					return out
				}
				doubt = doubt || layerDoubt
			}
			if colour, ok := flatGradient(layer); ok && i == 0 {
				flat = colour
			}
			image = image || layer != "none"
			drawn = drawn || isGradient(layer)
		}
		add(pBgImage, imageWord(image, drawn, flat))
	case "background":
		layers, ok := commaList(val)
		if !ok || len(layers) == 0 {
			return out
		}
		var last backLayer
		image, drawn, flat, placed := false, false, "", false
		for i, layer := range layers {
			// Only the last layer has a colour.
			if last, ok = readBackLayer(layer); !ok || last.colour != "" && i < len(layers)-1 {
				return out
			}
			doubt = doubt || last.doubt
			if last.image != "" && last.image != "none" {
				if one, ok := flatGradient(last.image); ok && !image {
					flat = one
				}
				image, drawn = true, drawn || isGradient(last.image)
			}
			placed = placed || last.placed
		}
		// A gradient with a size or a place may cover only part of the box.
		if placed {
			flat = ""
		}
		colour := last.colour
		if colour == "" {
			colour = "transparent"
		} else if _, kind := parseColour(colour); kind == colourOpaque {
			colour = opaqueValue
		}
		add(pBgColour, colour)
		add(pBgImage, imageWord(image, drawn, flat))
	case "white-space":
		switch val {
		case "normal", "nowrap", "pre", "pre-wrap", "pre-line", "break-spaces":
			add(pWhiteSpace, val)
		}
	}
	return out
}

// hashless is true for three or six hex digits, a colour without its #.
func hashless(v string) bool {
	if len(v) != 3 && len(v) != 6 {
		return false
	}
	for i := 0; i < len(v); i++ {
		if hexVal(v[i]) < 0 {
			return false
		}
	}
	return true
}

// The values of pBgImage. A gradient is drawn from the message alone, in colours this
// package does not work out, so the colour behind the text is not known. A gradient whose
// colours all look the same is that colour: bgFlat and the colour. A picture is fetched,
// and a mail app shows a message without its pictures until a person allows them. So a
// picture changes nothing: text has to be readable on the colour under it.
const (
	bgGradient = "image"
	bgPicture  = "picture"
	bgFlat     = "flat "
)

func imageWord(image, drawn bool, flat string) string {
	switch {
	case flat != "":
		return bgFlat + flat
	case drawn:
		return bgGradient
	case image:
		return bgPicture
	}
	return "none"
}

// isGradient is true for an image function that draws a gradient.
func isGradient(v string) bool {
	name, _, _ := strings.Cut(v, "(")
	return strings.Contains(name, "gradient")
}

var gradientWords = words("to at from in left right top bottom center circle ellipse closest-side " +
	"closest-corner farthest-side farthest-corner")

// flatGradient returns the colour of a gradient whose colours all look the same to a
// person, such as linear-gradient(#fff, #fefefe). It is used only to hide text of that
// colour. ok is false for any gradient this function does not read in full.
func flatGradient(v string) (colour string, ok bool) {
	open := strings.IndexByte(v, '(')
	if !isGradient(v) || open < 0 || v[len(v)-1] != ')' || strings.HasPrefix(v, "-webkit-gradient(") {
		return "", false
	}
	var first rgba
	for _, arg := range splitTop(v[open+1:len(v)-1], isComma) {
		for i, w := range cssWords(arg, "") {
			col, kind := parseColour(w)
			switch {
			case kind == colourValue && i > 0:
				return "", false // a comma is missing before it
			case kind == colourValue && col.a >= 1 && colour == "":
				first, colour = col, w
			case kind == colourValue && col.a >= 1 && contrast(col, first) < minContrast:
			case kind != colourValue && (gradientWords[w] || validLength(w) || validAngle(w)):
			default:
				return "", false
			}
		}
	}
	return colour, colour != ""
}

// validAngle is true for a number with an angle unit.
func validAngle(w string) bool {
	for _, unit := range []string{"deg", "grad", "rad", "turn"} {
		if number, found := strings.CutSuffix(w, unit); found && number != "" {
			_, ok := cssNumber(number)
			return ok
		}
	}
	return false
}

// originCoord maps a single transform-origin coordinate word or length to a normalized value.
func originCoord(w string, axisY bool) (string, bool) {
	switch w {
	case "center":
		return "50%", true
	case "left":
		return "0%", !axisY
	case "right":
		return "100%", !axisY
	case "top":
		return "0%", axisY
	case "bottom":
		return "100%", axisY
	}
	if validLength(w) {
		return w, true
	}
	return "", false
}

// parseTransformOrigin parses a 1-, 2-, or 3-value transform-origin into (x, y).
func parseTransformOrigin(f []string) (x, y string, ok bool) {
	if len(f) < 1 || len(f) > 3 {
		return "", "", false
	}
	if len(f) == 3 && !validArg('l', f[2]) {
		return "", "", false
	}
	if len(f) == 1 {
		if f[0] == "top" || f[0] == "bottom" {
			y, ok = originCoord(f[0], true)
			return "50%", y, ok
		}
		x, ok = originCoord(f[0], false)
		return x, "50%", ok
	}
	// Two values: allow vertical-first when the second is not also vertical.
	a, b := f[0], f[1]
	if (vertical[a] && !vertical[b]) || (horizontal[b] && !horizontal[a]) {
		a, b = b, a
	}
	x, okX := originCoord(a, false)
	y, okY := originCoord(b, true)
	return x, y, okX && okY
}

// hasDoubtImage is true when v calls an image or gradient function whose support differs
// across mail apps.
func hasDoubtImage(v string) bool {
	for _, fn := range []string{
		"paint", "image", "image-set", "-webkit-image-set", "cross-fade", "-webkit-cross-fade",
		"-webkit-gradient", "-webkit-linear-gradient", "-webkit-radial-gradient",
		"-webkit-repeating-linear-gradient", "-webkit-repeating-radial-gradient",
		"-moz-element", "-moz-linear-gradient", "-moz-radial-gradient",
		"-moz-repeating-linear-gradient", "-moz-repeating-radial-gradient",
	} {
		if hasFunc(v, fn) {
			return true
		}
	}
	return false
}

// hasTrailingEscape is true when s ends with an odd number of backslashes.
func hasTrailingEscape(s string) bool {
	s = cssTrim(s)
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// readImage reads the image at the start of v, and rest is what comes after it. Images can
// stand in each other, and each part is read once, so a deep one takes no longer than a flat
// one. set is true right inside an image-set, where a browser takes no other one. doubt is true
// when mail apps disagree on the image function.
func readImage(v string, set bool) (rest string, ok, doubt bool) {
	open := 0
	for open < len(v) && nameChar(v[open]) {
		open++
	}
	if open == len(v) || v[open] != '(' {
		return "", false, false
	}
	name := v[:open]
	switch {
	case name == "light-dark":
		rest, ok = readLightDark(v, func(v string) (string, bool) {
			if rest, ok := strings.CutPrefix(v, "none"); ok && (rest == "" || !nameChar(rest[0])) {
				return rest, true
			}
			r, ok, d := readImage(v, false)
			doubt = doubt || d
			return r, ok
		})
		return rest, ok, doubt
	case !imageFuncs[name] || set && strings.HasSuffix(name, "image-set"):
		return "", false, false
	case strings.HasSuffix(name, "image-set"):
		seenRes := map[string]bool{}
		for rest = v[open:]; rest[0] != ')'; {
			rest = strings.TrimLeft(rest[1:], cssSpaces)
			if rest != "" && (rest[0] == '"' || rest[0] == '\'') {
				rest = rest[skipString(rest, 0):]
			} else if rest, ok, _ = readImage(rest, true); !ok {
				return "", false, false
			}
			end := argEnd(rest)
			opts := cssWords(rest[:end], "")
			var hasRes, hasType bool
			resVal, typeVal := -1.0, ""
			for _, o := range opts {
				switch {
				case strings.HasPrefix(o, "type(") && o[len(o)-1] == ')' && !hasType:
					inner := cssTrim(o[len("type(") : len(o)-1])
					if inner == "" || (inner[0] != '"' && inner[0] != '\'') || skipString(inner, 0) != len(inner) {
						return "", false, false
					}
					hasType, typeVal = true, inner
				case !hasRes:
					r, rok := validImageSetRes(o)
					if !rok {
						return "", false, false
					}
					hasRes, resVal = true, r
				default:
					return "", false, false
				}
			}
			if hasRes {
				key := strconv.FormatFloat(resVal, 'g', -1, 64) + "|" + typeVal
				if seenRes[key] {
					return "", false, false
				}
				seenRes[key] = true
			}
			if rest = rest[end:]; rest == "" {
				return "", false, false
			}
		}
		return rest[1:], true, true
	}
	end := blockEnd(v, open)
	if end == len(v) {
		return "", false, false
	}
	inside, rest := v[open+1:end], v[end+1:]
	if name == "url" {
		addr := cssTrim(inside) // in quotes nothing stands beside them
		return rest, addr == "" || addr[0] != '"' && addr[0] != '\'' || skipString(addr, 0) == len(addr), false
	}
	if isGradient(name) {
		ok, doubt := validGradient(name, inside)
		return rest, ok, doubt
	}
	args, ok := commaList(inside)
	if !ok || len(args) == 0 {
		return "", false, false
	}
	switch name {
	case "image":
		if len(args) != 1 {
			return "", false, false
		}
		_, kind := parseColour(args[0])
		return rest, kind != colourBad, true
	case "paint":
		return rest, validName(args[0]), true
	case "cross-fade", "-webkit-cross-fade":
		if len(args) < 2 {
			return "", false, false
		}
		return rest, true, true
	case "-moz-element":
		return rest, true, true
	}
	return rest, true, false
}

// readLightDark reads the light-dark() at the start of v, which has two values that read takes
// from the start of what it gets. rest is what comes after it.
func readLightDark(v string, read func(string) (rest string, ok bool)) (rest string, ok bool) {
	rest = strings.TrimPrefix(v, "light-dark")
	for _, end := range []byte{',', ')'} {
		if rest, ok = read(strings.TrimLeft(rest[1:], cssSpaces)); !ok {
			return "", false
		}
		if rest = strings.TrimLeft(rest, cssSpaces); rest == "" || rest[0] != end {
			return "", false
		}
	}
	return rest[1:], true
}

// argEnd is where the argument at the start of v ends: at a comma, at the bracket that closes
// the function it is in, or at the end of v.
func argEnd(v string) int {
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '"', '\'':
			i = skipString(v, i) - 1
		case '\\':
			i++
		case '(', '[', '{':
			i = blockEnd(v, i)
		case ',', ')':
			return i
		}
	}
	return len(v)
}

// validLength is true for a length or a percentage. A number without a unit is one only
// when it is zero, and not as the result of math.
func validLength(v string) bool {
	l, ok := evalLength(v, lenCtx{16, 100, 16, nil})
	return ok && (!l.unitless || l.v == 0 && !strings.Contains(v, "("))
}

// wholeNumber reads a number without a point or an exponent.
func wholeNumber(v string) (n float64, ok bool) {
	n, ok = cssNumber(v)
	return n, ok && !strings.ContainsAny(v, ".e")
}

func validFontSize(v string) bool {
	if _, ok := fontSizeWords[v]; ok || v == "smaller" || v == "larger" || v == "math" {
		return true
	}
	return validLength(v) && !belowZero(v)
}

// validLineHeight is false for a number below 0, but math that gives one counts as 0.
func validLineHeight(v string) bool {
	if v == "normal" {
		return true
	}
	l, ok := evalLength(v, lenCtx{16, 16, 16, nil})
	return ok && (l.v >= 0 || strings.Contains(v, "("))
}

// validFontWeight is true for a font-weight: a word, a number from 1 to 1000, or math.
func validFontWeight(v string) bool {
	n, ok := fontWeight(v)
	return v == "normal" || v == "bold" || v == "bolder" || v == "lighter" || (ok && (n >= 1 && n <= 1000 || strings.Contains(v, "(")))
}

// fontWeight is the number that the font-weight v is, when it is one.
func fontWeight(v string) (float64, bool) {
	l, ok := evalLength(v, lenCtx{16, 100, 16, nil})
	return l.v, ok && l.unitless
}

// validFontFamily is true for a font-family: names with commas between them, each one a
// string in quotes, or words that can be names in CSS and are not a word for any property.
func validFontFamily(v string) bool {
	names := splitTop(v, isComma)
	size := len(names) - 1 // the commas
	for _, name := range names {
		size += len(name)
		if name = cssTrim(name); name == "" || globalWords[name] || name == "default" {
			return false
		}
		if name[0] == '"' || name[0] == '\'' {
			if skipString(name, 0) != len(name) {
				return false
			}
			continue
		}
		for _, w := range cssFields(name) {
			if !validName(w) {
				return false
			}
		}
	}
	return size == len(v) // and a name between each two commas
}

// validName is true for a word that can be a name in CSS: letters, digits, - and _, with no
// digit at the start.
func validName(w string) bool {
	if start := strings.TrimPrefix(w, "-"); start == "" || (start[0] >= '0' && start[0] <= '9') {
		return false
	}
	for i := 0; i < len(w); i++ {
		if !nameChar(w[i]) {
			return false
		}
	}
	return true
}

// slant reads how far oblique letters lean: an angle of a quarter turn at most. One
// browser looks at the number and not at its unit, so 100grad is too much for it and 2rad
// is not. sure is false when the number and the angle do not agree.
func slant(w string) (ok, sure bool) {
	in := func(v float64) bool { return v >= -90 && v <= 90 }
	for unit, degrees := range map[string]float64{"deg": 1, "grad": 0.9, "rad": 180 / math.Pi, "turn": 360} {
		number, found := strings.CutSuffix(w, unit)
		if n, plain := fontWeight(number); found && plain && !strings.Contains(w, "(") {
			return in(n) || in(n*degrees), in(n) == in(n*degrees)
		}
	}
	return false, false
}

// fontShorthand finds the size and the line height in the words of a font shorthand, as
// in "bold 0/0 a". at is where the size is in them, or -1 for a font of the system.
func fontShorthand(f []string) (size, line string, at int, ok bool) {
	if len(f) == 1 && systemFonts[f[0]] {
		return "13px", "normal", -1, true
	}
	for i, w := range f {
		if fontLeadWords[w] {
			continue
		}
		if leans, _ := slant(w); validFontWeight(w) || (i > 0 && f[i-1] == "oblique" && leans) {
			continue // a weight such as 400, or how far the letters lean
		}
		size, line, hasLine := strings.Cut(w, "/")
		if !hasLine {
			line = "normal"
		}
		// A size must be followed by a family.
		if !validFontSize(size) || !validLineHeight(line) || i == len(f)-1 {
			return "", "", 0, false
		}
		return size, line, i, true
	}
	return "", "", 0, false
}

var listBulletWords = words("disc circle square")
var listDecimalWords = words("decimal decimal-leading-zero")
var listAlphaWords = words("lower-alpha upper-alpha lower-latin upper-latin")
var listRomanWords = words("lower-roman upper-roman")

// parseListStyleType parses a list-style-type value from raw CSS text (preserving quoted
// strings). Empty string markers return "none"; other quoted strings carry a "str:" prefix;
// symbols(...) and unknown identifiers return opaqueValue so callers stay conservative.
func parseListStyleType(raw string) (string, bool) {
	s := cssTrim(unescape(raw))
	if s == "" {
		return "", false
	}
	if s[0] == '"' || s[0] == '\'' {
		if skipString(s, 0) != len(s) {
			return "", false
		}
		text := unquote(s[1:max(1, len(s)-1)])
		if text == "" {
			return "none", true
		}
		return "str:" + text, true
	}
	low := asciiLower(s)
	if low == "none" || listBulletWords[low] || listDecimalWords[low] || listAlphaWords[low] || listRomanWords[low] {
		return low, true
	}
	if strings.HasPrefix(low, "symbols(") {
		return opaqueValue, true
	}
	if validName(low) {
		return opaqueValue, true
	}
	return "", false
}

// parseListStyle parses the list-style shorthand into (type, position, ok).
// Omitted sub-properties reset to their initial values ("disc" and "outside").
func parseListStyle(raw string) (lt, lp string, ok bool) {
	s := cssTrim(unescape(raw))
	if s == "" {
		return "", "", false
	}
	toks := cssWords(s, "")
	if len(toks) == 0 || len(toks) > 3 {
		return "", "", false
	}
	hasType, hasPos, hasImg := false, false, false
	noneCount := 0
	lt, lp = "disc", "outside"
	for _, tok := range toks {
		if tok[0] == '"' || tok[0] == '\'' {
			if hasType {
				return "", "", false
			}
			parsed, good := parseListStyleType(tok)
			if !good {
				return "", "", false
			}
			lt, hasType = parsed, true
			continue
		}
		low := asciiLower(tok)
		switch {
		case low == "none":
			noneCount++
			if noneCount > 2 {
				return "", "", false
			}
		case low == "inside" || low == "outside":
			if hasPos {
				return "", "", false
			}
			lp, hasPos = low, true
		case strings.Contains(low, "(") && !strings.HasPrefix(low, "symbols("):
			if hasImg {
				return "", "", false
			}
			if rest, good, _ := readImage(low, false); !good || rest != "" {
				return "", "", false
			}
			hasImg = true
			if isGradient(low) {
				lt, hasType = opaqueValue, true
			}
		default:
			if hasType {
				return "", "", false
			}
			parsed, good := parseListStyleType(tok)
			if !good {
				return "", "", false
			}
			lt, hasType = parsed, true
		}
	}
	if noneCount == 2 && (hasType || hasImg) {
		return "", "", false
	}
	if noneCount > 0 && !hasType {
		lt = "none"
	}
	return lt, lp, true
}

var firstCells = words("auto 1 1/2 1/auto 1/span1 span1 1/1 1/1/2/2 1/1/auto/auto")

// firstPlace is true for a place in a grid that keeps a box in the first column of the first row.
func firstPlace(name, val string) bool {
	val = strings.ReplaceAll(val, " ", "")
	if firstCells[val] && (name != "grid-column-end" && name != "grid-row-end" || val == "auto" || val == "span1") {
		return true
	}
	if strings.HasPrefix(name, "grid-row") { // more rows: the others still stand beside it
		a, b, _ := strings.Cut(val, "/")
		return (a == "1" || a == "auto") && !strings.HasPrefix(b, "-") || strings.HasPrefix(val, "span") && b == ""
	}
	return false
}
