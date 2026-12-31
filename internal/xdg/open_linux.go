package xdg

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"path/filepath"
	"time"
)

// opener is xdg-open, by its path: a name is looked for in PATH, which others
// may change. A variable for the tests.
var opener = "/usr/bin/xdg-open"

// openTimeout is how long the end of xdg-open is waited for: it may be the one
// of the browser.
const openTimeout = 10 * time.Second

// OpenURL opens a web page in the default browser.
func OpenURL(page string) error {
	u, err := url.Parse(page)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("not a web page") // err would quote it
	}

	return open(u.String())
}

// OpenFolder shows the content of dir in the file manager, which runs nothing of
// it whatever its name. Without a file manager on the bus, dir is opened with the
// application of the folders.
func OpenFolder(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("not an absolute path")
	}
	const manager = "org.freedesktop.FileManager1"
	uri := (&url.URL{Scheme: "file", Path: dir}).String()
	if call(manager, "/org/freedesktop/FileManager1", manager+".ShowFolders", []string{uri}, "") == nil {
		return nil
	}

	return open(dir)
}

// open runs xdg-open on target, a URL or an absolute path: never an option.
func open(target string) error {
	cmd := exec.CommandContext(context.Background(), opener, target) //nolint:gosec // G204: see above
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(openTimeout):
		return nil
	}
}
