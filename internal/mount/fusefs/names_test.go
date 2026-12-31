package fusefs

import "testing"

// F9: names no system, or only Windows, cannot show.
func TestNamesThatCannotBeShown(t *testing.T) {
	odd := []string{"a\x00b", "line\nbreak", "NUL", "aux.txt", "COM1"}
	for _, windows := range []bool{true, false} {
		a := newFakeAPI(t)
		dr := a.dataroom("dr-1", "Projects", "editor")
		for _, name := range append([]string{"console.txt"}, odd...) {
			a.file(dr, "", name, []byte("x"))
		}
		h := newHarness(t, a)
		h.fs.opts.WindowsNames = windows
		got := h.list(t, "/Projects")
		want := 1
		if !windows {
			want = len(odd) // all but the NUL, and console.txt
		}
		if _, ok := got["console.txt"]; !ok || len(got) != want {
			t.Errorf("windows %t: listed %v", windows, got)
		}
		if _, ok := got["a\x00b"]; ok {
			t.Error("a name with a NUL is listed")
		}
		if !windows {
			continue
		}
		for _, name := range []string{"nul", "Com1.log", "tab\t.txt"} {
			p := "/Projects/" + name
			if e, _ := h.fs.Create(p, FlagWrite|FlagExcl, 0); e != EINVAL {
				t.Errorf("Create(%q) = %v", name, e)
			}
			if e := h.fs.Mkdir(p, 0); e != EINVAL {
				t.Errorf("Mkdir(%q) = %v", name, e)
			}
			if e := h.fs.Rename("/Projects/console.txt", p); e != EINVAL {
				t.Errorf("Rename to %q = %v", name, e)
			}
			if _, e := h.stat(t, p); e != ENOENT {
				t.Errorf("Getattr(%q) = %v", name, e)
			}
		}
	}
}
