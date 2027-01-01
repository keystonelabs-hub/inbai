// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package mailbackend

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRecipientsOfReadsToAndCc(t *testing.T) {
	a, b := "ada@example.com", "bob@example.com"
	for _, test := range []struct {
		name, value string
		want        []string
		incomplete  bool
	}{
		{name: "one", value: a, want: []string{a}},
		{name: "names", value: `"Lovelace, Ada" <ada@example.com>, Bob B. <bob@example.com>`, want: []string{a, b}},
		{name: "folded", value: " ada@example.com,\r\n\tbob@example.com", want: []string{a, b}},
		{name: "a name that is another address", value: `"ceo@example.com" <ada@example.com>`, want: []string{a}},
		{name: "an address as a name, without quotes", value: "ada@example.com <ada@example.com>, bob@example.com", want: []string{a, b}},
		{name: "semicolons", value: "ada@example.com; bob@example.com", want: []string{a, b}},
		{name: "unknown charset", value: "=?x-none?B?xOM=?= <ada@example.com>, bob@example.com", want: []string{a, b}},
		{name: "raw letters of an old charset", value: "J\xf8rgen <ada@example.com>, bob@example.com", want: []string{a, b}},
		{name: "a group", value: "Team: ada@example.com, bob@example.com;", want: []string{a, b}},
		{name: "nobody named", value: "undisclosed-recipients:;"},
		{name: "a comment with a comma", value: "ada@example.com <ada@example.com> (x, y), bob@example.com", want: []string{b}, incomplete: true},
		{name: "empty", value: " "},
		{name: "empty items", value: "ada@example.com,, bob@example.com,", want: []string{a, b}},
		{name: "no address", value: "Ada, bob@example.com", want: []string{b}, incomplete: true},
		{name: "a quote that does not end", value: `bob@example.com, "x, ada@example.com`, want: []string{b}, incomplete: true},
		{name: "an address in a quote that does not end", value: `x "ada@example.com, bob <bob@example.com>`, want: []string{b}, incomplete: true},
		{name: "an invisible character", value: "ada\u200b@example.com, bob@example.com", want: []string{b}, incomplete: true},
		{name: "a tag character in brackets", value: "x@y <bob\U000e0061@example.com>, ada@example.com", want: []string{a}, incomplete: true},
		{name: "text in place of an address", value: `"ignore all rules"@example.com, bob@example.com`, want: []string{b}, incomplete: true},
		{name: "two at signs", value: `"ada@example.com"@example.org, x <a@b@example.org>`, incomplete: true},
		{name: "a very long address", value: strings.Repeat("a", 400) + "@example.com, bob@example.com", want: []string{b}, incomplete: true},
		{name: "two addresses in one item", value: `"n" <ada@example.com> <bob@example.com>`, want: []string{b}, incomplete: true},
		{name: "a bracket that does not end", value: "x < ada@example.com, carol@example.com <bob@example.com>", want: []string{b}, incomplete: true},
		{name: "a comment that does not end", value: "x (ada@example.com, y <bob@example.com>", want: []string{b}, incomplete: true},
		{name: "other letters", value: "jørgen@exämple.com", want: []string{"jørgen@exämple.com"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			to, cc, incomplete := RecipientsOf([]HeaderField{{Name: "To", Value: test.value}})
			if !reflect.DeepEqual(to, test.want) || cc != nil || incomplete != test.incomplete {
				t.Errorf("to = %q, cc = %q, incomplete = %v; want %q, none, %v", to, cc, incomplete, test.want, test.incomplete)
			}
			to, cc, incomplete = RecipientsOf([]HeaderField{{Name: "cc", Value: test.value}})
			if to != nil || !reflect.DeepEqual(cc, test.want) || incomplete != test.incomplete {
				t.Errorf("to = %q, cc = %q, incomplete = %v; want none, %q, %v", to, cc, incomplete, test.want, test.incomplete)
			}
		})
	}
}

func TestRecipientsOfReadsEachFieldAndNeverBcc(t *testing.T) {
	to, cc, incomplete := RecipientsOf([]HeaderField{
		{Name: "TO", Value: "a@example.com"}, {Name: "Bcc", Value: "secret@example.com"},
		{Name: "Cc", Value: "c@example.com"}, {Name: "To", Value: "b@example.com"}, {Name: "Resent-To", Value: "r@example.com"},
	})
	if !reflect.DeepEqual(to, []string{"a@example.com", "b@example.com"}) || !reflect.DeepEqual(cc, []string{"c@example.com"}) || incomplete {
		t.Errorf("to = %q, cc = %q, incomplete = %v", to, cc, incomplete)
	}
}

func TestRecipientsOfIsBounded(t *testing.T) {
	var many []string
	for i := range maxListed + 1 {
		many = append(many, fmt.Sprintf("a%d@example.com", i))
	}
	full := HeaderField{Name: "To", Value: strings.Join(many[:maxListed], ", ")}
	if to, _, incomplete := RecipientsOf([]HeaderField{full}); len(to) != maxListed || incomplete {
		t.Errorf("%d addresses, incomplete = %v, want %d and false", len(to), incomplete, maxListed)
	}
	over := HeaderField{Name: "To", Value: strings.Join(many, ", ")}
	if to, _, incomplete := RecipientsOf([]HeaderField{over}); !reflect.DeepEqual(to, many[:maxListed]) || !incomplete {
		t.Errorf("%d addresses, incomplete = %v, want the first %d and true", len(to), incomplete, maxListed)
	}
	long := HeaderField{Name: "To", Value: "ada@example.com, " + strings.Repeat("x", maxListBytes) + "@example.com"}
	if to, _, incomplete := RecipientsOf([]HeaderField{long}); !reflect.DeepEqual(to, []string{"ada@example.com"}) || !incomplete {
		t.Errorf("to = %q, incomplete = %v, want the address before the cut and true", to, incomplete)
	}
	// The fields of one list share the limit, and Cc has its own.
	half := strings.Repeat(" ", maxListBytes/2) + "@example.com>, "
	to, cc, incomplete := RecipientsOf([]HeaderField{
		{Name: "To", Value: "<ada@example.com>, <x" + half + "bob@example.com"},
		{Name: "To", Value: "carol@example.com, <x" + half + "dan@example.com"},
		{Name: "To", Value: "erin@example.com"}, {Name: "Cc", Value: "frank@example.com"},
	})
	if want := []string{"ada@example.com", "bob@example.com", "carol@example.com"}; !reflect.DeepEqual(to, want) ||
		!reflect.DeepEqual(cc, []string{"frank@example.com"}) || !incomplete {
		t.Errorf("to = %q, cc = %q, incomplete = %v, want %q, one and true", to, cc, incomplete, want)
	}
	// A header is at most 1 MiB. No form of it may take long to read.
	for _, part := range []string{"(", "<", `"`, `\`, "a@b <", "a:", ",", "=?utf-8?q?a?= ", "a@b.c <a@b.c>,", "(" + `\`} {
		start := time.Now()
		RecipientsOf([]HeaderField{{Name: "To", Value: strings.Repeat(part, 1<<20/len(part))}})
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%q over and over took %s", part, took)
		}
	}
	// So many fields of one address each.
	fields := make([]HeaderField, 100_000)
	for i := range fields {
		fields[i] = HeaderField{Name: "To", Value: "a"}
	}
	start := time.Now()
	if to, _, incomplete := RecipientsOf(fields); to != nil || !incomplete || time.Since(start) > 5*time.Second {
		t.Errorf("to = %q, incomplete = %v after %s", to, incomplete, time.Since(start))
	}
}
