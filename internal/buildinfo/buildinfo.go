// Package buildinfo holds the build-time identity of the desktop client.
package buildinfo

import (
	"fmt"
	"runtime"
)

// ProdAPIBaseURL is the production Retyc API, always passed explicitly.
const ProdAPIBaseURL = "https://api.retyc.com"

// Version is set at link time with -ldflags "-X .../buildinfo.Version=...",
// without the leading "v" of the tag (1.2.3, as goreleaser's {{ .Version }}).
var Version = "dev"

// UserAgent returns the User-Agent announced to the Retyc API. It is distinct
// from the one of retyc-cli.
func UserAgent() string {
	return fmt.Sprintf("retyc-desktop/%s (%s/%s)", Version, runtime.GOOS, runtime.GOARCH)
}
