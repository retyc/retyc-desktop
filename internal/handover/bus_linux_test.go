package handover

import (
	"slices"
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/xdg/bustest"
)

// recorder returns an opener that keeps what the system is asked in opened.
func recorder(opened *[]string) opener {
	return func(id string, l Launch) error {
		*opened = append([]string{id}, l.Paths...)

		return nil
	}
}

// recorded is what recorder keeps of a launch: the agent looks at the paths
// itself.
func recorded(id string, l Launch, _ string) []string { return append([]string{id}, l.Paths...) }

func TestBus(t *testing.T) {
	bustest.Start(t)
	const id = "com.example.test"
	if err := openAgent(id, Launch{}); err == nil {
		t.Error("a launch is delivered without an agent")
	}
	got := make(chan []string, 4) // no lock: one message at a time
	err := Serve(id, Receiver{
		Show:    func(token string) { got <- []string{"show", token} },
		Send:    func(paths []string, token string) { got <- append([]string{"send", token}, paths...) },
		Refused: func() { got <- []string{"refused"} },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		l    Launch
		want []string
		fail bool
	}{
		{l: Launch{Token: "gnome/x_TIME42"}, want: []string{"show", "gnome/x_TIME42"}}, //nolint:gosec // G101: no secret
		{l: Launch{Token: "a b"}, want: []string{"show", ""}},
		{l: Launch{Send: true}, want: []string{"send", ""}},
		{
			l:    Launch{Send: true, Token: "t", Paths: []string{"/a b/é\n", "/x\xff", "/a/../-n"}},
			want: []string{"send", "t", "/a b/é\n", "/x\xff", "/-n"},
		},
		{l: Launch{Send: true, Paths: []string{"/a", "b"}}, want: []string{"refused"}, fail: true},
	} {
		if err := openAgent(id, c.l); (err != nil) != c.fail {
			t.Errorf("%q: %v", c.want, err)
		}
		if m := <-got; !slices.Equal(m, c.want) {
			t.Errorf("got %q, want %q", m, c.want)
		}
	}
	if err := Serve(id, Receiver{}); err == nil {
		t.Error("two agents listen")
	}
}

func TestAcceptedPaths(t *testing.T) {
	long := []byte("/" + strings.Repeat("a", maxPath-1))
	for name, c := range map[string]struct {
		raw [][]byte
		ok  bool
	}{
		"none":      {nil, true},
		"longest":   {[][]byte{long}, true},
		"too long":  {[][]byte{append(slices.Clone(long), 'a')}, false},
		"empty":     {[][]byte{{}}, false},
		"relative":  {[][]byte{[]byte("a")}, false},
		"zero":      {[][]byte{[]byte("/a\x00b")}, false},
		"too many":  {make([][]byte, maxPaths+1), false},
		"too heavy": {slices.Repeat([][]byte{long}, maxBytes/maxPath+1), false},
	} {
		if _, ok := acceptedPaths(c.raw); ok != c.ok {
			t.Errorf("%s: accepted = %t", name, ok)
		}
	}
	if got := cleanToken(strings.Repeat("a", maxToken+1)); got != "" {
		t.Error("a token too long is kept")
	}
}
