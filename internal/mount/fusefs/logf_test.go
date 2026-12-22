package fusefs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/retyc/retyc-cli/core/vfs"
)

func TestSafeLogfDropsErrorText(t *testing.T) {
	var got string
	logf := SafeLogf(func(format string, args ...any) { got = fmt.Sprintf(format, args...) })
	err := fmt.Errorf("create /secret/plan.docx: %w", vfs.ErrForbidden)
	logf("upload failed: dataroom %s, size %d, at %v: %s", "dr-1", 12, time.Second, err)
	if strings.Contains(got, "secret") || strings.Contains(got, "plan.docx") {
		t.Fatalf("a name reached the log: %q", got)
	}
	if !strings.Contains(got, "dr-1") || !strings.Contains(got, "EACCES") || !strings.Contains(got, "12") {
		t.Fatalf("the IDs and the errno are missing: %q", got)
	}
	logf("%s", errors.New("plain"))
	if got != "EIO" {
		t.Fatalf("an unknown error = %q, want EIO", got)
	}
}
