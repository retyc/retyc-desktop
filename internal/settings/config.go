package settings

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
)

// Duration is a time.Duration written as in retyc-cli ("30s", "5m").
type Duration time.Duration

// D returns d as a time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// String formats d as retyc-cli writes it ("1m", "30s", "0s").
func (d Duration) String() string {
	s := time.Duration(d).String()
	// time.Duration writes 1m0s; the CLI and humans write 1m.
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}

	return s
}

// MarshalYAML implements yaml.Marshaler.
func (d Duration) MarshalYAML() (any, error) { return d.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler: a duration with its unit.
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	*d = v

	return nil
}

// ParseDuration reads a duration with its unit ("30s"); "0" alone is zero.
func ParseDuration(s string) (Duration, error) {
	s = strings.TrimSpace(s)
	if s == "0" {
		return 0, nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration with a unit (e.g. 30s, 5m)", s)
	}

	return Duration(v), nil
}

// Config is the settings of the agent. The YAML keys are those of retyc-cli.
type Config struct {
	API     API     `yaml:"api"`
	Desktop Desktop `yaml:"desktop"`
}

// API is the section api.
type API struct {
	// BaseURL is the Retyc API, without trailing slash.
	BaseURL     string      `yaml:"base_url"`
	Concurrency Concurrency `yaml:"concurrency"`
	Retry       Retry       `yaml:"retry"`
}

// Concurrency is api.concurrency: requests at once, 1 to MaxConcurrency.
type Concurrency struct {
	Upload   int `yaml:"upload"`
	Download int `yaml:"download"`
}

// Retry is api.retry, the handling of rate-limited requests.
type Retry struct {
	MaxWait     Duration `yaml:"max_wait"`
	MaxAttempts int      `yaml:"max_attempts"`
}

// Desktop is the section of the settings of the desktop client only.
type Desktop struct {
	// Autostart launches the agent when the user logs in.
	Autostart bool `yaml:"autostart"`
	// ExplorerMenu adds « Envoyer avec Retyc » to the menu of Explorer.
	ExplorerMenu bool `yaml:"explorer_menu"`
}

// Bounds of the settings, those of retyc-cli.
const (
	MaxConcurrency  = 32
	MaxRetryAttempt = 100
	MinRetryWait    = Duration(time.Second)
	MaxRetryWait    = Duration(10 * time.Minute)
)

// Defaults returns the settings of a machine without settings file: those of
// retyc-cli.
func Defaults() Config {
	return Config{
		API: API{
			BaseURL:     buildinfo.ProdAPIBaseURL,
			Concurrency: Concurrency{Upload: 4, Download: 4},
			Retry:       Retry{MaxWait: Duration(30 * time.Second), MaxAttempts: 10},
		},
		Desktop: Desktop{Autostart: true, ExplorerMenu: true},
	}
}

// FieldError is a setting that is not valid: Key is its YAML key, Kind what
// is wrong (the interface words it), Min and Max the bounds when there are.
type FieldError struct {
	Key  string
	Kind ErrorKind
	Min  string
	Max  string
}

// ErrorKind is what is wrong with a setting.
type ErrorKind string

// The kinds of FieldError.
const (
	ErrRange        ErrorKind = "range"         // a number between Min and Max
	ErrDurationSpan ErrorKind = "duration-span" // a duration between Min and Max
	ErrNotDuration  ErrorKind = "not-duration"  // not a duration with a unit
	ErrNotNumber    ErrorKind = "not-number"    // not a whole number
	ErrURL          ErrorKind = "url"           // not an https URL (http for localhost)
)

// Error implements error, in English, for the logs.
func (e FieldError) Error() string {
	return fmt.Sprintf("%s: %s %s %s", e.Key, e.Kind, e.Min, e.Max)
}

// Validate returns what is wrong in c, with the bounds of retyc-cli.
func (c Config) Validate() []FieldError {
	var errs []FieldError
	for _, n := range []struct {
		key      string
		v, lo, h int
	}{
		{"api.concurrency.upload", c.API.Concurrency.Upload, 1, MaxConcurrency},
		{"api.concurrency.download", c.API.Concurrency.Download, 1, MaxConcurrency},
		{"api.retry.max_attempts", c.API.Retry.MaxAttempts, 1, MaxRetryAttempt},
	} {
		if n.v < n.lo || n.v > n.h {
			errs = append(errs, FieldError{Key: n.key, Kind: ErrRange, Min: strconv.Itoa(n.lo), Max: strconv.Itoa(n.h)})
		}
	}
	if c.API.Retry.MaxWait < MinRetryWait || c.API.Retry.MaxWait > MaxRetryWait {
		errs = append(errs, FieldError{
			Key: "api.retry.max_wait", Kind: ErrDurationSpan,
			Min: MinRetryWait.String(), Max: MaxRetryWait.String(),
		})
	}
	if _, err := CheckAPIURL(c.API.BaseURL); err != nil {
		errs = append(errs, FieldError{Key: "api.base_url", Kind: ErrURL})
	}

	return errs
}

// CheckAPIURL accepts an https URL, or an http one on the local machine, and
// returns it without trailing slash. Its errors never quote raw, which may
// hold a password, and reach the log and the error box.
func CheckAPIURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("the API URL is not a URL")
	}
	if !WebURLAllowed(u) {
		return "", errors.New("the API URL must be https (http for localhost only)")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", errors.New("the API URL must have no query, fragment or user")
	}

	return strings.TrimRight(u.String(), "/"), nil
}

// WebURLAllowed reports whether u may be opened or called: https, or http
// on the local machine.
func WebURLAllowed(u *url.URL) bool {
	h := u.Hostname()
	local := h == "localhost" || h == "127.0.0.1" || h == "::1"

	return u.Scheme == "https" || u.Scheme == "http" && local
}

// Normalized returns c without the trailing slash of the URL.
func (c Config) Normalized() Config {
	if u, err := CheckAPIURL(c.API.BaseURL); err == nil {
		c.API.BaseURL = u
	}

	return c
}

// ErrInvalid wraps the error of a settings file that cannot be used: the
// agent stops rather than run on other settings than the user wrote.
var ErrInvalid = errors.New("invalid settings")

// Load reads the settings at path over the defaults: a key left out keeps
// its default. A missing file gives the defaults. An unknown key, a value
// of the wrong type or out of bounds is ErrInvalid.
func Load(path string) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path) //nolint:gosec // G304: the agent's own settings file
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("reading the settings: %w", pathless(err))
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return Defaults(), fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	c = c.Normalized()
	if errs := c.Validate(); len(errs) > 0 {
		return Defaults(), fmt.Errorf("%w: %w", ErrInvalid, errs[0])
	}

	return c, nil
}

// header starts the settings file.
const header = `# Retyc Desktop settings, edited from the menu of the icon.
# The keys are those of retyc-cli (doc/configuration.md); desktop is the
# section of the desktop client. A key left out takes its default.
`

// Save writes c to path, after checking it, through a temporary file
// renamed over the old one.
func Save(path string, c Config) error {
	c = c.Normalized()
	if errs := c.Validate(); len(errs) > 0 {
		return fmt.Errorf("%w: %w", ErrInvalid, errs[0])
	}
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return fmt.Errorf("encoding the settings: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encoding the settings: %w", err)
	}

	return writeAtomic(path, buf.Bytes())
}

// pathless returns the cause of a file error without the path it quotes.
func pathless(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		return le.Err
	}

	return err
}

// writeAtomic replaces path with b, synced to disk before the rename.
func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(path), pathless(err))
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(path), pathless(err))
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("writing %s: %w", filepath.Base(path), pathless(err))
	}

	return nil
}

// ErrKeepOld wraps the failure to rename the old settings file to
// config.old once migrated: the YAML file is in force all the same, the
// agent goes on.
var ErrKeepOld = errors.New("the old settings file could not be renamed")

// Migrate turns the settings file of the first version (key = value:
// api_url, autostart) into the YAML one, when there is no YAML one yet. The
// old file is kept as config.old (ErrKeepOld when it cannot be: not fatal).
// It reports whether it migrated. Its errors name files by their base name.
func Migrate(p Paths) (bool, error) {
	if _, err := os.Stat(p.Config()); err == nil {
		return false, nil
	}
	f, err := os.Open(p.LegacyConfig())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the old settings: %w", pathless(err))
	}
	c, err := readLegacy(f)
	_ = f.Close()
	if err != nil {
		return false, fmt.Errorf("%w: %s: %w", ErrInvalid, filepath.Base(p.LegacyConfig()), err)
	}
	if err := Save(p.Config(), c); err != nil {
		return false, err
	}
	if err := os.Rename(p.LegacyConfig(), p.LegacyConfig()+".old"); err != nil {
		return true, fmt.Errorf("%w: %w", ErrKeepOld, pathless(err))
	}

	return true, nil
}

// readLegacy reads the key = value settings of the first version.
func readLegacy(f *os.File) (Config, error) {
	c := Defaults()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("line %d: expected key = value", n)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "api_url":
			u, err := CheckAPIURL(value)
			if err != nil {
				return c, fmt.Errorf("line %d: %w", n, err)
			}
			c.API.BaseURL = u
		case "autostart":
			b, err := strconv.ParseBool(value)
			if err != nil {
				return c, fmt.Errorf("line %d: autostart: %q is not true or false", n, value)
			}
			c.Desktop.Autostart = b
		default:
			return c, fmt.Errorf("line %d: unknown key %q", n, key)
		}
	}
	if err := sc.Err(); err != nil {
		return c, fmt.Errorf("reading the old settings: %w", err)
	}

	return c, nil
}
