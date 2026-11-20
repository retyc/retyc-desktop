package buildinfo

import (
	"fmt"
	"runtime"
	"testing"
)

func TestUserAgent(t *testing.T) {
	orig := Version
	t.Cleanup(func() { Version = orig })

	tests := []struct {
		version string
		want    string
	}{
		{"dev", fmt.Sprintf("retyc-desktop/dev (%s/%s)", runtime.GOOS, runtime.GOARCH)},
		// make and goreleaser both strip the tag's leading "v".
		{"1.2.3", fmt.Sprintf("retyc-desktop/1.2.3 (%s/%s)", runtime.GOOS, runtime.GOARCH)},
	}
	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			Version = tt.version
			if got := UserAgent(); got != tt.want {
				t.Errorf("UserAgent() = %q, want %q", got, tt.want)
			}
		})
	}
}
