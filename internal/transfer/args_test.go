package transfer

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	dir := t.TempDir()
	abs := filepath.Join(dir, "é clair", "a.txt")
	tests := []struct {
		name    string
		args    []string
		options []string
		paths   []string
		send    bool
	}{
		{name: "none"},
		{name: "no send", args: []string{"--autostart"}, options: []string{"--autostart"}},
		{name: "empty transfer", args: []string{"--send"}, send: true},
		{name: "absolute", args: []string{"--send", abs}, paths: []string{abs}, send: true},
		{
			name: "relative and empty", args: []string{"--send", "b.txt", "", "sub/"},
			paths: []string{filepath.Join(dir, "b.txt"), filepath.Join(dir, "sub")}, send: true,
		},
		{
			name: "a path is never an option", args: []string{"-x", "--send", "--version", "--send"}, options: []string{"-x"},
			paths: []string{filepath.Join(dir, "--version"), filepath.Join(dir, "--send")}, send: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			options, paths, send := SplitArgs(tt.args, dir)
			if !slices.Equal(options, tt.options) || !slices.Equal(paths, tt.paths) || send != tt.send {
				t.Fatalf("SplitArgs(%q) = %q, %q, %t", tt.args, options, paths, send)
			}
		})
	}
}

func TestFixRoot(t *testing.T) {
	for _, tt := range []struct{ goos, in, want string }{
		{"windows", `C:"`, `C:\`},
		{"windows", `C:\a b\c.txt`, `C:\a b\c.txt`},
		{"linux", `/a"`, `/a"`},
	} {
		if got := fixRoot(tt.goos, tt.in); got != tt.want {
			t.Errorf("fixRoot(%s, %s) = %s, want %s", tt.goos, tt.in, got, tt.want)
		}
	}
}
