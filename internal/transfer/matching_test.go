package transfer

import (
	"math/rand/v2"
	"testing"

	coreui "github.com/retyc/retyc-cli/core/ui"
)

// Whatever the order of each listing, the files that the core writes are those
// listed.
func TestMatchingAnyOrder(t *testing.T) {
	alphabet := []string{
		"a", "A", "b", "/", "/", ".", ".txt", "..", " ", "_", " (2)", " (2)", "(2)", " (3)", "<", ":", `\`, "\x1b",
		"CON", "nul", "é", "ſ", "*", "\u202e",
	}
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: the same cases at each run
	for range 20_000 {
		files := make([]ReceivedFile, 2+rng.IntN(6))
		names := make([]string, len(files))
		for i := range files {
			// Some names come again, with or without a number.
			switch {
			case i > 0 && rng.IntN(3) == 0:
				names[i] = names[rng.IntN(i)] + []string{"", " (2)", " (3)"}[rng.IntN(3)]
			default:
				for range 1 + rng.IntN(5) {
					names[i] += alphabet[rng.IntN(len(alphabet))]
				}
			}
			files[i] = ReceivedFile{Name: coreui.FileName(names[i]), Size: int64(rng.IntN(2))}
		}
		order := rng.Perm(len(files))
		listed := make([]string, len(files))
		for i, j := range order {
			listed[i] = names[j]
		}
		rules := []treeRules{{}, {foldCase: true}, {foldCase: true, windows: true}}[rng.IntN(3)]
		local := localTreeNames(listed, rules)
		m := newMatching(files)
		for i, j := range order {
			if !m.add(local[i], files[j].Size, false) || !m.add(local[i], files[j].Size, true) {
				t.Fatalf("%q written as %q: %q refused (%+v)", listed, local, local[i], rules)
			}
		}
		if m.left != 0 {
			t.Fatalf("%q: %d left", listed, m.left)
		}
	}
}

func TestMatching(t *testing.T) {
	files := []ReceivedFile{{Name: "a.txt"}, {Name: "a (2).txt"}}
	for _, order := range [][]string{{"a.txt", "a (2).txt"}, {"a (2).txt", "a.txt"}} {
		m := newMatching(files)
		for _, name := range order {
			if !m.add(name, 0, true) {
				t.Errorf("%q: %q refused", order, name)
			}
		}
		if m.left != 0 || m.add("a (3).txt", 0, false) {
			t.Errorf("%q: left %d", order, m.left)
		}
	}
	// The first choice for "a (2)" has to change: it is the only one left for
	// "a (2) (2)".
	m := newMatching([]ReceivedFile{{Name: "a"}, {Name: "a"}, {Name: "a (2)"}})
	for _, name := range []string{"a", "a (2)", "a (2) (2)"} {
		if !m.add(name, 0, true) {
			t.Errorf("%q refused", name)
		}
	}
}
