package ui

import (
	"context"
	"log/slog"
	"strings"
	"testing"
)

// TestWailsLoggerDropsCalls pins the level of the logger of Wails: a call of
// the page, logged by Wails at Debug or Info with its arguments, never
// reaches agent.log.
func TestWailsLoggerDropsCalls(t *testing.T) {
	if WailsLogLevel < slog.LevelWarn {
		t.Fatalf("WailsLogLevel = %v: the calls of the page would be logged", WailsLogLevel)
	}
	var b strings.Builder
	l := NewWailsLogger(&b)
	for _, level := range []slog.Level{slog.LevelDebug, slog.LevelInfo} {
		if l.Enabled(context.Background(), level) {
			t.Fatalf("level %v enabled", level)
		}
		l.Log(context.Background(), level, "Call Binding", "method", "Bridge.Unlock", "args", `["s3cret-pass"]`)
	}
	if strings.Contains(b.String(), "s3cret") {
		t.Fatalf("the log carries a call argument: %s", b.String())
	}
	for key := range redactedKeys {
		l.Error("failed", key, "s3cret-plan.docx")
	}
	if strings.Contains(b.String(), "s3cret") {
		t.Fatalf("the log carries a value of the page: %s", b.String())
	}
	l.Warn("tray icon failed")
	if !strings.Contains(b.String(), "tray icon failed") {
		t.Fatalf("warnings are lost: %q", b.String())
	}
}

func TestWailsLoggerTray(t *testing.T) {
	var b strings.Builder
	l := NewWailsLogger(&b)
	l.Error("systray error: failed to register: The name is not activatable")
	if b.Len() != 0 {
		t.Errorf("logged %q", b.String())
	}
	l.Error("systray error: failed to export")
	if b.Len() == 0 {
		t.Error("another error is dropped")
	}
}
