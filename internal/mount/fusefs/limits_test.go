package fusefs

import (
	"math"
	"testing"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"
)

func TestOpenHandlesAreCapped(t *testing.T) {
	w := newWorld(t)
	w.fs.mu.Lock()
	for i := range uint64(maxHandles) {
		w.fs.handles[1<<40+i] = &handle{}
	}
	w.fs.mu.Unlock()
	if e, _ := w.fs.Open("/Projects/Readme.md", 0); e != EMFILE {
		t.Errorf("Open = %v", e)
	}
	if e, _ := w.fs.Create("/Projects/new.txt", FlagWrite, 0); e != EMFILE {
		t.Errorf("Create = %v", e)
	}
	w.fs.mu.Lock()
	clear(w.fs.handles)
	w.fs.mu.Unlock()
	if w.api.node(w.projects, "", "new.txt") != nil {
		t.Error("the refused file was created")
	}
}

// I1: a spool that keeps going away ends the operation.
func TestUtimensGivesUp(t *testing.T) {
	w := newWorld(t)
	e, fh := w.fs.Open("/Projects/Readme.md", FlagWrite)
	if e != OK {
		t.Fatal(e)
	}
	w.fs.mu.Lock()
	sp := w.fs.handles[fh].sp
	sp.path = "/elsewhere" // pin never finds it there
	w.fs.mu.Unlock()
	if e := w.fs.Utimens("/Projects/Readme.md", make([]time.Time, 2)); e != EBUSY {
		t.Errorf("Utimens = %v, want EBUSY", e)
	}
	w.fs.mu.Lock()
	sp.path = "/Readme.md"
	w.fs.mu.Unlock()
	w.fs.Release("/Projects/Readme.md", fh)
}

// I2: sizes no storage has.
func TestAbsurdSizes(t *testing.T) {
	if st := nodeStat(vfs.Node{Type: vfs.TypeFile, Size: -1}); st.Size != 0 {
		t.Errorf("a negative size gives %d", st.Size)
	}
	w := newWorld(t)
	w.api.mu.Lock()
	w.api.used, w.api.free = math.MaxInt64, math.MaxInt64
	w.api.mu.Unlock()
	var st Statfs
	if e := w.fs.Statfs("/Projects", &st); e != OK || st.Blocks < st.BlocksFree || st.Blocks != (1<<64-2)/statfsBlockSize {
		t.Errorf("Statfs = %+v, %v", st, e)
	}
}
