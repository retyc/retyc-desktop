package transfer

import (
	"slices"
	"strings"
	"testing"
)

func TestExpirations(t *testing.T) {
	limit := func(n int) *Limits { return &Limits{MaxExpiration: &n} }
	for _, tt := range []struct {
		name    string
		limits  *Limits
		want    []int
		initial int
	}{
		{"unknown", nil, expirations, DefaultExpiration},
		{"no limit", &Limits{}, expirations, DefaultExpiration},
		{"zero is no limit", limit(0), expirations, DefaultExpiration},
		{"three days", limit(259200), []int{3600, 43200, 86400, 259200}, DefaultExpiration},
		{"half a day", limit(43200), []int{3600, 43200}, 43200},
		{"under every choice", limit(2000), []int{2000}, 2000},
	} {
		got := Expirations(tt.limits)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
		if p := PickExpiration(DefaultExpiration, got); p != tt.initial {
			t.Errorf("%s: default %d, want %d", tt.name, p, tt.initial)
		}
	}
}

func TestFormCheck(t *testing.T) {
	r, f := Form{Recipients: "A@x.fr; b@y.fr,a@X.fr\n", Title: " t ", Message: " m\n", Expiration: 3600}.check()
	if f != nil || !slices.Equal(r.recipients, []string{"a@x.fr", "b@y.fr"}) || r.title != "t" || r.message != "m" {
		t.Fatalf("check = %+v, %+v", r, f)
	}
	r, f = Form{Recipients: `"Dupont, Jean" <J@x.fr>; Eve <eve@y.fr>`}.check()
	if f != nil || !slices.Equal(r.recipients, []string{"j@x.fr", "eve@y.fr"}) {
		t.Fatalf("names: %+v, %+v", r, f)
	}
	for _, tt := range []struct {
		name string
		form Form
		want Failure
	}{
		{"not an address", Form{Recipients: "a@x.fr bob"}, Failure{Problem: ProblemRecipient, Name: "bob"}},
		{"the first of several", Form{Recipients: "Al <a@x.fr>, bob, eve"}, Failure{Problem: ProblemRecipient, Name: "bob"}},
		{"no domain", Form{Recipients: "a@host"}, Failure{Problem: ProblemRecipient, Name: "a@host"}},
		{
			"six recipients",
			Form{Recipients: "a@x.fr b@x.fr c@x.fr d@x.fr e@x.fr f@x.fr"},
			Failure{Problem: ProblemTooManyRecipients, Max: MaxRecipients},
		},
		{"long title", Form{Title: strings.Repeat("é", MaxTitle+1)}, Failure{Problem: ProblemTitle, Max: MaxTitle}},
		{"short expiration", Form{Expiration: 1799}, Failure{Problem: ProblemExpiration}},
	} {
		if _, f := tt.form.check(); f == nil || *f != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, f, tt.want)
		}
	}
	if _, f := (Form{Title: strings.Repeat("é", MaxTitle)}).check(); f != nil {
		t.Errorf("a title of the longest length: %+v", f)
	}
}
