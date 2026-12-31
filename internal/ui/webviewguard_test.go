package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The guard of the window relies on a message of Wails: another version may
// word it otherwise, and the agent would then end with its window.
func TestWebviewErrorMark(t *testing.T) {
	dir, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}",
		"github.com/wailsapp/wails/v3").Output()
	if err != nil {
		t.Fatalf("finding Wails: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)),
		"internal", "webview2", "pkg", "edge", "chromium.go"))
	if err != nil {
		t.Fatalf("reading Wails: %v", err)
	}
	if !strings.Contains(string(src), `log.Printf("`+webviewErrorMark) {
		t.Errorf("Wails no longer logs %q before it exits: review guardWebview", webviewErrorMark)
	}
}
