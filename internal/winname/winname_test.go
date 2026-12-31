package winname

import "testing"

func TestIsDevice(t *testing.T) {
	for _, name := range []string{
		"CON", "nul", "NUL.txt", "aux.tar.gz", "Com1", "LPT9.doc", "com¹",
		"con .txt", "CONIN$",
	} {
		if !IsDevice(name) {
			t.Errorf("%q is a device", name)
		}
	}
	for _, name := range []string{
		"", "console", "null.txt", "COM", "COM10", "my con",
		".nul", "contrat.docx", "auxiliaire",
	} {
		if IsDevice(name) {
			t.Errorf("%q is not a device", name)
		}
	}
}
