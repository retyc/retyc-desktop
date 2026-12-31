package handover

import (
	"testing"
	"unsafe"
)

func TestReadable(t *testing.T) {
	text := []uint16{'{', '}', 0}
	for _, tt := range []struct {
		name string
		m    copyData
		want bool
	}{
		{"whole", copyData{wailsMessageData, 6, &text[0]}, true},
		{"not terminated", copyData{wailsMessageData, 4, &text[0]}, false},
		{"without data", copyData{wailsMessageData, 6, nil}, false},
		{"of another kind", copyData{1, 6, &text[0]}, false},
	} {
		got := readable(uintptr(unsafe.Pointer(&tt.m))) //nolint:gosec // G103: as Windows gives it
		if got != tt.want {
			t.Errorf("%s: %t", tt.name, got)
		}
	}
	if readable(0) {
		t.Error("a message without a structure is read")
	}
}
