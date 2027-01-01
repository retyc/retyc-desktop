package ui

import (
	"context"
	"io"
	"log/slog"
	"strings"
)

// WailsLogLevel is the least level of the messages of Wails that reach the
// log. Wails logs the calls of the page at Debug and Info, with their
// arguments: the passphrase is one (Bridge.Unlock). Never lower it.
const WailsLogLevel = slog.LevelWarn

// redactedKeys are the attributes in which Wails puts what comes from the page
// or goes to it: arguments (the form of a transfer), results (its link and
// passphrase), files dropped.
var redactedKeys = map[string]bool{
	"args": true, "payload": true, "uri": true, "url": true, "result": true, "details": true, "data": true,
}

// NewWailsLogger returns the logger given to Wails: warnings and errors
// only, to w, without the values of redactedKeys.
func NewWailsLogger(w io.Writer) *slog.Logger {
	return slog.New(withoutTrayError{slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: WailsLogLevel,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if redactedKeys[a.Key] {
				a.Value = slog.StringValue("(redacted)")
			}

			return a
		},
	})})
}

// withoutTrayError drops the error of Wails at each start on a Linux desktop
// that shows no icon: the agent expects it, and logs it in its own words.
type withoutTrayError struct{ slog.Handler }

// Handle implements slog.Handler.
func (h withoutTrayError) Handle(ctx context.Context, r slog.Record) error {
	if strings.HasPrefix(r.Message, "systray error: failed to register:") {
		return nil
	}

	return h.Handler.Handle(ctx, r)
}
