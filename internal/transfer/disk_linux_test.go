package transfer

import "testing"

func TestFreeSpace(t *testing.T) {
	if free, ok := freeSpace(t.TempDir()); !ok || free == 0 {
		t.Errorf("free space = %d, %t", free, ok)
	}
}
