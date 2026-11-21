// Package settings holds where the agent keeps its files and the few settings
// that are not set through the interface (spec § 8.5): the API URL, for
// development, and the launch at session start.
//
// Everything lives in one directory per user, %LOCALAPPDATA%\Retyc on
// Windows:
//
//	config     the settings file (optional, see Load)
//	vault\     the login token and the key identity, sealed (package vault)
//	logs\      the agent's log (no secret, no file or dataroom name)
//	webview\   the data of the WebView2 of the agent's window
package settings

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
)

// dirName is the name of the agent's directory.
const dirName = "Retyc"

// Paths are the places of the agent's files under one root directory.
type Paths struct {
	Root string
}

// DefaultPaths returns the directory of the current user: %LOCALAPPDATA%\Retyc
// on Windows, the user config directory elsewhere.
func DefaultPaths() (Paths, error) {
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return Paths{Root: filepath.Join(base, dirName)}, nil
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return Paths{}, fmt.Errorf("locating the user directory: %w", err)
	}

	return Paths{Root: filepath.Join(base, dirName)}, nil
}

// Config is the settings file.
func (p Paths) Config() string { return filepath.Join(p.Root, "config") }

// Vault is the directory of the sealed secrets.
func (p Paths) Vault() string { return filepath.Join(p.Root, "vault") }

// Logs is the directory of the log files.
func (p Paths) Logs() string { return filepath.Join(p.Root, "logs") }

// WebView is the user data directory of the WebView2 of the window.
func (p Paths) WebView() string { return filepath.Join(p.Root, "webview") }

// Settings are the values of the settings file.
type Settings struct {
	// APIURL is the Retyc API, without trailing slash. Production unless
	// the file says otherwise.
	APIURL string
	// Autostart registers the agent to start with the user session.
	Autostart bool
}

// Defaults returns the settings of a machine without settings file.
func Defaults() Settings {
	return Settings{APIURL: buildinfo.ProdAPIBaseURL, Autostart: true}
}

// Load reads the settings file at path. A missing file gives the defaults.
//
// The file is made of "key = value" lines; blank lines and lines starting
// with "#" are ignored. The keys:
//
//	api_url    the Retyc API, https:// (http:// for localhost only)
//	autostart  true or false: launch the agent when the user logs in
//
// An unknown key or a wrong value is an error: a setting meant for a
// development API must not silently fall back to production.
func Load(path string) (Settings, error) {
	s := Defaults()
	f, err := os.Open(path) //nolint:gosec // G304: the path is the agent's own settings file
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("reading the settings: %w", err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return s, fmt.Errorf("settings line %d: expected key = value", n)
		}
		if err := s.set(strings.TrimSpace(key), strings.TrimSpace(value)); err != nil {
			return s, fmt.Errorf("settings line %d: %w", n, err)
		}
	}
	if err := sc.Err(); err != nil {
		return s, fmt.Errorf("reading the settings: %w", err)
	}

	return s, nil
}

func (s *Settings) set(key, value string) error {
	switch key {
	case "api_url":
		u, err := checkAPIURL(value)
		if err != nil {
			return err
		}
		s.APIURL = u
	case "autostart":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("autostart: %q is not true or false", value)
		}
		s.Autostart = b
	default:
		return fmt.Errorf("unknown key %q", key)
	}

	return nil
}

// checkAPIURL accepts an https URL, or an http one on the local machine.
func checkAPIURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("api_url: %q is not a URL", raw)
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", fmt.Errorf("api_url: %q must be https (http for localhost only)", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", fmt.Errorf("api_url: %q must have no query, fragment or user", raw)
	}

	return strings.TrimRight(u.String(), "/"), nil
}
