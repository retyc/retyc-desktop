package transfer

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestParseRecipients(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       []string // what is not an address starts with "!"
	}{
		{"nothing", " ,;\n ", nil},
		{"every separator", "a@x.fr,b@x.fr;c@x.fr d@x.fr\te@x.fr\r\nf@x.fr\u00a0g@x.fr", []string{
			"a@x.fr", "b@x.fr", "c@x.fr", "d@x.fr", "e@x.fr", "f@x.fr", "g@x.fr",
		}},
		{"lower case, once", "A@X.fr a@x.fr bob", []string{"a@x.fr", "!bob"}},
		{"all the invalid ones, in order", "bob, a@x.fr; c@host b@x.fr @x.fr", []string{
			"!bob", "a@x.fr", "!c@host", "b@x.fr", "!@x.fr",
		}},
		{"a name", "Jean Dupont <Jean.Dupont@acme.fr>", []string{"jean.dupont@acme.fr"}},
		{"no blank", "Jean<j@x.fr>Paul<p@x.fr>", []string{"j@x.fr", "p@x.fr"}},
		{"names", "Jean Dupont <j@x.fr>, Élodie D'Arc <e@x.fr>; <p@x.fr>\nPaul <q@x.fr>", []string{
			"j@x.fr", "e@x.fr", "p@x.fr", "q@x.fr",
		}},
		{"a comma in a name", "Dupont, Jean <j@x.fr>, Martin, Paul <p@x.fr>", []string{"j@x.fr", "p@x.fr"}},
		{"one comma at most", "bob, eve, Jean <j@x.fr>", []string{"!bob", "j@x.fr"}},
		{"no name after the comma", "bob, <j@x.fr>", []string{"!bob", "j@x.fr"}},
		{"ambiguous: a name", "bob, Jean <j@x.fr>", []string{"j@x.fr"}},
		{"addresses by blanks before a name", "a@x.fr b@x.fr Bob <bob@x.fr>", []string{"a@x.fr", "b@x.fr", "bob@x.fr"}},
		{"a quoted word before an address", `a@x.fr, "Eve" e@x.fr <b@x.fr>`, []string{"a@x.fr", "!Eve", "e@x.fr", "b@x.fr"}},
		{"a word before a quoted name", `bob, "Dupont, Jean" <j@x.fr>`, []string{"!bob", "j@x.fr"}},
		{"a quoted name", `"Dupont; \"JJ\" <x@y.fr>, Jean" <j@x.fr>, "a@b.fr" <p@x.fr>`, []string{"j@x.fr", "p@x.fr"}},
		{"a name that is another address", "ceo@acme.fr <eve@x.fr>", []string{"ceo@acme.fr", "eve@x.fr"}},
		{"quotation marks around", "'a@x.fr' \"b@x.fr\" “c@x.fr” 'd@x.fr, e@x.fr'", []string{
			"a@x.fr", "b@x.fr", "c@x.fr", "d@x.fr", "e@x.fr",
		}},
		{"names and addresses", "a@x.fr, Dupont, Jean <j@x.fr>, b@x.fr", []string{"a@x.fr", "j@x.fr", "b@x.fr"}},
		{"a word before a semicolon is no name", "bob; Jean <j@x.fr>", []string{"!bob", "j@x.fr"}},
		{"a bad address with a name", "Jean <jean>, Paul <>, Eve <e@x.fr>", []string{"!jean", "!Paul", "!<>", "e@x.fr"}},
		{"unclosed", `Jean <j@x.fr, "b@x.fr c@x.fr`, []string{"!Jean", "!<j@x.fr", "b@x.fr", "c@x.fr"}},
		{"a comma in the address", `"a,b"@x.fr`, []string{`!a,b"@x.fr`}},
		{"invisible characters", "\u202aa@x.fr\u202c, b\u200b@x.fr \ufeff", []string{"a@x.fr", "!b\u200b@x.fr"}},
		{"not a text", "a@x.fr \xff<\xff", []string{"a@x.fr", "!\xff<\xff"}},
	} {
		var got []string
		found, ok := ParseRecipients(tt.text)
		if !ok {
			t.Errorf("%s: refused", tt.name)
		}
		for _, r := range found {
			if r.Valid && strings.ContainsAny(r.Address, ", ;\n") {
				t.Errorf("%s: %q does not survive being joined", tt.name, r.Address)
			}
			if !r.Valid {
				r.Address = "!" + r.Address
			}
			got = append(got, r.Address)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestIsAddress(t *testing.T) {
	for _, a := range []string{
		"a@x.fr", "o'brien+x@sub-domain.x.fr", "Élodie@société.fr", "e\u0301lodie@x.fr", "用户@例子.中国", "a@हिन्दी.भारत",
		"1@2.fr",
	} {
		if !isAddress(a) {
			t.Errorf("%q is refused", a)
		}
	}
	for _, a := range []string{
		"", "a", "@x.fr", "a@", "a@x", "a@x.", "a@.fr", "a@x..fr", "a@-x.fr", "a@x-.fr", "a@x_y.fr", "a@[1.2.3.4]", "a@x.fr'",
		"a@b@x.fr", "a b@x.fr", "Al <a@x.fr>", "a@x.fr(c)", "a\u3164@x.fr", "a\u034f@x.fr", "a\ufe0f@x.fr", "a\u200b@x.fr",
		"a\u2800@x.fr", "a\u202e@x.fr", "a@x\u3164.fr", "a@x\u034f.fr", "a@x\u00ad.fr", "a\xff@x.fr", "a@x.fr\u00a0",
	} {
		if isAddress(a) {
			t.Errorf("%q is taken", a)
		}
	}
}

func TestParseRecipientsIsBounded(t *testing.T) {
	list := func(n int) string {
		var out strings.Builder
		for i := range n {
			fmt.Fprintf(&out, "a%d@x.fr ", i)
		}

		return out.String()
	}
	if found, ok := ParseRecipients(list(maxPieces)); !ok || len(found) != maxPieces {
		t.Errorf("at the bound: %d, %t", len(found), ok)
	}
	if found, ok := ParseRecipients(strings.Repeat("a@x.fr ", 2*maxPieces)); !ok || len(found) != 1 {
		t.Errorf("repeated: %d, %t", len(found), ok)
	}
	for name, text := range map[string]string{
		"pieces": list(maxPieces + 1), "text": strings.Repeat(" ", maxRecipientsText+1), "paste": list(150_000),
	} {
		if _, ok := ParseRecipients(text); ok {
			t.Errorf("%s: not refused", name)
		}
		if _, f := (Form{Recipients: text}).check(); f == nil || f.Problem != ProblemTooManyRecipients {
			t.Errorf("%s: the form has %+v", name, f)
		}
	}
}

func FuzzParseRecipients(f *testing.F) {
	for _, s := range []string{"a@x.fr, Jean <j@x.fr>", `"a\`, `"a" <<b>`, "<\n>", "\xff\"<"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		var joined, addrs []string
		found, ok := ParseRecipients(text)
		if !ok {
			return
		}
		for _, r := range found {
			if r.Address == "" {
				t.Errorf("an empty piece of %q", text)
			}
			if r.Valid {
				addrs = append(addrs, r.Address)
			}
		}
		// As the page sends them.
		again, _ := ParseRecipients(strings.Join(addrs, ", "))
		for _, r := range again {
			joined = append(joined, r.Address)
		}
		if !slices.Equal(joined, addrs) {
			t.Errorf("%q becomes %q", addrs, joined)
		}
	})
}
