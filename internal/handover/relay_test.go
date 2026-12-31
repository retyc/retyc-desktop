package handover

import "testing"

func TestAcceptable(t *testing.T) {
	text := []uint16{'{', '}', 0}
	for _, tt := range []struct {
		name string
		size uint32
		want bool
	}{
		{"this gate", 6, true},
		{"Wails, one byte more", 7, true},
		{"not terminated", 4, false},
		{"empty", 0, false},
		{"one byte", 1, false},
		{"too large", maxMessage + 2, false},
	} {
		read := func(i uint32) uint16 {
			if int(i) >= len(text) {
				t.Fatalf("%s: read of character %d", tt.name, i)
			}

			return text[i]
		}
		if got := acceptable(tt.size, read); got != tt.want {
			t.Errorf("%s: %t", tt.name, got)
		}
	}
}
