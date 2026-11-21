package ui

import (
	"io"
	"log/slog"
)

// WailsLogLevel is the least level of the messages of Wails that reach the
// log. Wails logs the calls of the page at Debug and Info, with their
// arguments: the passphrase is one (Bridge.Unlock). Never lower it.
const WailsLogLevel = slog.LevelWarn

// NewWailsLogger returns the logger given to Wails: warnings and errors
// only, to w.
func NewWailsLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: WailsLogLevel}))
}
