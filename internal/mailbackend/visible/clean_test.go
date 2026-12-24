// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanRemovesInvisibleCharacters(t *testing.T) {
	for _, row := range []struct {
		name, in, want string
		removed        bool
	}{
		{"tag characters", "hello\U000E0049\U000E0047\U000E004E\U000E004F\U000E0052\U000E0045 world", "hello world", true},
		{"tag characters at the start", "\U000E0001\U000E0020x", "x", true},
		{"zero-width space between letters", "p\u200Ba\u200By", "pay", true},
		{"word joiner and invisible operators", "a\u2060b\u2061c\u2062d\u2063e\u2064f\u2065g", "abcdefg", true},
		{"direction override", "abc\u202Edef\u202C", "abcdef", true},
		{"direction embedding", "\u202Aabc\u202B\u202D", "abc", true},
		{"direction isolates", "a\u2066b\u2067c\u2068d\u2069e", "abcde", true},
		{"deprecated format characters", "a\u206Ab\u206Fc", "abc", true},
		{"variation selector run", "a\uFE00\uFE01\uFE02\uFE0D", "a", true},
		{"variation selector supplement", "a\U000E0100\U000E01EFb", "ab", true},
		{"emoji selector run", "a\uFE0F\uFE0F\uFE0F", "a\uFE0F", true},
		{"emoji selector at the start", "\uFE0Fabc", "abc", true},
		{"emoji selector after a space", "a \uFE0Fb \uFE0Ec", "a b c", true},
		{"C0 controls", "a\x00b\x01c\x08d\x0Be\x0Cf\x1Fg", "abcdefg", true},
		{"ANSI escape", "ok\x1b[2K\x1b[1A gone", "ok[2K[1A gone", true},
		{"DEL", "a\x7Fb", "ab", true},
		{"C1 controls", "a\u0080b\u0085c\u009Bd\u009Fe", "abcde", true},
		{"mongolian vowel separator", "a\u180Eb", "ab", true},
		{"interlinear annotation", "a\uFFF9b\uFFFAc\uFFFBd", "abcd", true},
		{"combining grapheme joiner", "a\u034Fb", "ab", true},
		{"hangul fillers", "a\u115Fb\u1160c\u3164d\uFFA0e", "abcde", true},
		{"khmer inherent vowels", "a\u17B4b\u17B5c", "abc", true},
		{"musical format characters", "a\U0001D173b\U0001D17Ac", "abc", true},
		{"shorthand format characters", "a\U0001BCA0b\U0001BCA3c", "abc", true},
		{"braille blank run", "a\u2800\u2800\u2800\u2800b", "ab", true},
		{"braille blank run with fillers", "a\u2800\u200B\u2800\u00AD\u2800b", "ab", true},
		{"zero-width non-joiner between latin letters", "ab\u200Ccd", "abcd", true},
		{"zero-width joiner between latin letters", "ab\u200Dcd", "abcd", true},
		{"zero-width joiner at the end of arabic", "\u0645\u200D", "\u0645", true},
		{"joiner run", "\u0645\u200C\u200C\u200C\u0646", "\u0645\u200C\u0646", true},

		{"soft hyphen", "soft\u00ADhyphen", "softhyphen", false},
		{"byte order mark", "\uFEFFtext", "text", false},
		{"direction marks", "a\u200Eb\u200Fc\u061Cd", "abcd", false},

		{"plain", "Hello, world.\r\n\tTabbed line\n", "Hello, world.\r\n\tTabbed line\n", false},
		{"empty", "", "", false},
		{"danish", "Rødgrød med fløde på æøå ÆØÅ", "Rødgrød med fløde på æøå ÆØÅ", false},
		{"polish", "Zażółć gęślą jaźń ąę", "Zażółć gęślą jaźń ąę", false},
		{"cjk", "日本語 中文 한국어", "日本語 中文 한국어", false},
		{"hebrew", "שָׁלוֹם עולם", "שָׁלוֹם עולם", false},
		{"arabic", "السلام عليكم", "السلام عليكم", false},
		{"persian with a non-joiner", "می\u200Cخواهم", "می\u200Cخواهم", false},
		{"devanagari with a joiner", "क\u094D\u200Dष", "क\u094D\u200Dष", false},
		{"arabic number sign", "\u0600\u0601\u0605 \u06DD \u070F \u08E2", "\u0600\u0601\u0605 \u06DD \u070F \u08E2", false},
		{"no-break space", "a\u00A0b\u202Fc\u3000d", "a\u00A0b\u202Fc\u3000d", false},
		{"emoji", "ok 👍 🎉", "ok 👍 🎉", false},
		{"emoji with a skin tone", "\U0001F44D\U0001F3FD", "\U0001F44D\U0001F3FD", false},
		{"emoji family", "\U0001F468\u200D\U0001F469\u200D\U0001F467\u200D\U0001F466", "\U0001F468\u200D\U0001F469\u200D\U0001F467\u200D\U0001F466", false},
		{"emoji family with skin tones", "\U0001F468\U0001F3FB\u200D\U0001F469\U0001F3FF\u200D\U0001F467\U0001F3FD", "\U0001F468\U0001F3FB\u200D\U0001F469\U0001F3FF\u200D\U0001F467\U0001F3FD", false},
		{"emoji with a selector", "\u2764\uFE0F \u263A\uFE0E 1\uFE0F\u20E3", "\u2764\uFE0F \u263A\uFE0E 1\uFE0F\u20E3", false},
		{"emoji with a selector and a joiner", "\U0001F3F3\uFE0F\u200D\U0001F308 \u2764\uFE0F\u200D\U0001F525", "\U0001F3F3\uFE0F\u200D\U0001F308 \u2764\uFE0F\u200D\U0001F525", false},
		{"mongolian letter with a selector", "\u1820\u180B\u1821\u180F", "\u1820\u180B\u1821\u180F", false},
		{"mongolian selectors after other text", "a\u180Bb\u180C\u180D \u180F", "ab ", true},
		{"mongolian selectors in a row", "\u1820\u180B\u180C\u180D", "\u1820\u180B", true},
		{"one braille blank", "a\u2800b \u2800\u2800 c", "a\u2800b \u2800\u2800 c", false},
		{"braille letters", "\u2801\u2803\u2809", "\u2801\u2803\u2809", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			out, removed := Clean(row.in)
			if out != row.want || removed != row.removed {
				t.Errorf("Clean(%q) = %q, %v; want %q, %v", row.in, out, removed, row.want, row.removed)
			}
			again, more := Clean(out)
			if again != out || more {
				t.Errorf("Clean of its result = %q, %v; want no change", again, more)
			}
		})
	}
}

func TestCleanInvalidUTF8(t *testing.T) {
	out, removed := Clean("a\xff\xfeb\xc3")
	if !utf8.ValidString(out) || out != "a\uFFFD\uFFFDb\uFFFD" || removed {
		t.Errorf("Clean = %q, %v", out, removed)
	}
}

func TestPreview(t *testing.T) {
	for _, row := range []struct{ name, in, want string }{
		{"empty", "", ""},
		{"only white space", " \n\t ", ""},
		{"one line", "  Hello,\n\n  world.\t Bye\u00A0now  ", "Hello, world. Bye now"},
		{"short", "æøå", "æøå"},
	} {
		if got := Preview(row.in); got != row.want {
			t.Errorf("%s: Preview = %q, want %q", row.name, got, row.want)
		}
	}
	long := Preview(strings.Repeat("æ", 300))
	if utf8.RuneCountInString(long) != 256 || long != strings.Repeat("æ", 256) {
		t.Errorf("long preview has %d characters, want 256", utf8.RuneCountInString(long))
	}
	// The cut does not leave a space at the end.
	words := Preview(strings.Repeat("a", 255) + " b c")
	if words != strings.Repeat("a", 255) {
		t.Errorf("preview at a word end = %q", words[250:])
	}
	if got := Preview(strings.Repeat("ab ", 200)); utf8.RuneCountInString(got) > 256 || strings.HasSuffix(got, " ") {
		t.Errorf("preview of words has %d characters, ends %q", utf8.RuneCountInString(got), got[len(got)-3:])
	}
}
