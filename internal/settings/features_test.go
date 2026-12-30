package settings

import (
	"fmt"
	"strings"
	"testing"
)

func TestMountEnabled(t *testing.T) {
	cases := []struct {
		goos, value string
		want, logs  bool
	}{
		{"windows", "", false, false},
		{"windows", "1", true, false},
		{"windows", "true", true, false},
		{"windows", "T", true, false},
		{"windows", "0", false, false},
		{"windows", "false", false, false},
		{"windows", "yes-SECRET", false, true},
		{"windows", " 1", false, true},
		{"linux", "1", false, false},
		{"darwin", "true", false, false},
	}
	for _, tc := range cases {
		var log strings.Builder
		got := mountEnabled(tc.goos, tc.value, func(format string, args ...any) {
			fmt.Fprintf(&log, format, args...)
		})
		if got != tc.want || (log.Len() > 0) != tc.logs {
			t.Errorf("%s, %q: %t, log %q; want %t, logged %t", tc.goos, tc.value, got, log.String(), tc.want, tc.logs)
		}
		if strings.Contains(log.String(), "SECRET") {
			t.Errorf("the log carries the value: %q", log.String())
		}
	}
}
