package settings

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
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
	Cache   Cache   `yaml:"cache"`
	Mount   Mount   `yaml:"mount"`
	Desktop Desktop `yaml:"desktop"`
}

// API is the section api.
type API struct {
	// BaseURL is the Retyc API, without trailing slash.
	BaseURL string `yaml:"base_url"`
	// UnsafeWrite acknowledges uploads before the API has stored them.
	UnsafeWrite bool        `yaml:"unsafe_write"`
	Concurrency Concurrency `yaml:"concurrency"`
	Retry       Retry       `yaml:"retry"`
}

// Concurrency is api.concurrency: requests at once, 1 to MaxConcurrency.
type Concurrency struct {
	List     int `yaml:"list"`
	Upload   int `yaml:"upload"`
	Download int `yaml:"download"`
}

// Retry is api.retry, the handling of rate-limited requests.
type Retry struct {
	MaxWait     Duration `yaml:"max_wait"`
	MaxAttempts int      `yaml:"max_attempts"`
}

// Cache is the section cache (memory store only).
type Cache struct {
	TTL         Duration `yaml:"ttl"`
	MaxStale    Duration `yaml:"max_stale"`
	NegativeTTL Duration `yaml:"negative_ttl"`
}

// Mount is the section mount.
type Mount struct {
	ReadOnly bool `yaml:"read_only"`
	// SpoolDir is the directory of the files being written; empty is
	// Paths.Spool.
	SpoolDir string `yaml:"spool_dir"`
	// DrainTimeout bounds the wait for the files being sent at unmount; 0
	// does not wait.
	DrainTimeout Duration `yaml:"drain_timeout"`
	// LocalFiles are patterns of names never sent (path.Match).
	LocalFiles []string `yaml:"local_files"`
}

// Desktop is the section of the settings of the desktop client only.
type Desktop struct {
	// Autostart launches the agent when the user logs in.
	Autostart bool `yaml:"autostart"`
	// ExplorerMenu adds « Envoyer avec Retyc » to the menu of Explorer.
	ExplorerMenu bool `yaml:"explorer_menu"`
	// Drive is "auto" (the first free letter from R:, the one used last
	// time when free) or a letter, "R:".
	Drive string `yaml:"drive"`
}

// Bounds of the settings, those of retyc-cli.
const (
	MaxConcurrency  = 32
	MaxRetryAttempt = 100
	MinRetryWait    = Duration(time.Second)
	MaxRetryWait    = Duration(10 * time.Minute)
	// DriveAuto is the Desktop.Drive of the first free letter.
	DriveAuto = "auto"
)

// Defaults returns the settings of a machine without settings file: those
// of retyc-cli, but cache.max_stale, 0 for the desktop (a folder opened
// shows what the API holds, as the Linux driver does).
func Defaults() Config {
	return Config{
		API: API{
			BaseURL:     buildinfo.ProdAPIBaseURL,
			Concurrency: Concurrency{List: 4, Upload: 4, Download: 4},
			Retry:       Retry{MaxWait: Duration(30 * time.Second), MaxAttempts: 10},
		},
		Cache: Cache{TTL: Duration(time.Minute), NegativeTTL: Duration(time.Second)},
		Mount: Mount{
			DrainTimeout: Duration(5 * time.Minute),
			LocalFiles:   DefaultLocalFiles(),
		},
		Desktop: Desktop{Autostart: true, ExplorerMenu: true, Drive: DriveAuto},
	}
}

// LocalFilesNone is the value of mount.local_files, alone, that stands for
// no pattern (as in retyc-cli).
const LocalFilesNone = "none"

// DefaultLocalFiles is the default of mount.local_files, as in retyc-cli:
// editors' swap and backup files (not the lock files of office suites,
// which tell the users of a dataroom that a document is open).
func DefaultLocalFiles() []string {
	return []string{".*.swp", ".*.swx", "*~", "4913"}
}

// FieldError is a setting that is not valid: Key is its YAML key, Kind what
// is wrong (the interface words it), Min and Max the bounds when there are.
type FieldError struct {
	Key  string
	Kind ErrorKind
	Min  string
	Max  string
	// Value is the faulty item of a list.
	Value string
}

// ErrorKind is what is wrong with a setting.
type ErrorKind string

// The kinds of FieldError.
const (
	ErrRange        ErrorKind = "range"         // a number between Min and Max
	ErrDurationMin  ErrorKind = "duration-min"  // a duration of at least Min
	ErrDurationZero ErrorKind = "duration-zero" // 0, or a duration of at least Min
	ErrDurationSpan ErrorKind = "duration-span" // a duration between Min and Max
	ErrNotDuration  ErrorKind = "not-duration"  // not a duration with a unit
	ErrNotNumber    ErrorKind = "not-number"    // not a whole number
	ErrURL          ErrorKind = "url"           // not an https URL (http for localhost)
	ErrPattern      ErrorKind = "pattern"       // not a pattern of a file name
	ErrPatternBroad ErrorKind = "pattern-broad" // a pattern that matches ordinary documents
	ErrDrive        ErrorKind = "drive"         // not auto nor a letter D: to Z:
	ErrPath         ErrorKind = "path"          // not an absolute path
)

// Error implements error, in English, for the logs.
func (e FieldError) Error() string {
	return fmt.Sprintf("%s: %s %s %s %s", e.Key, e.Kind, e.Min, e.Max, e.Value)
}

// Validate returns what is wrong in c, with the bounds of retyc-cli.
func (c Config) Validate() []FieldError {
	errs := c.validateNumbers()
	errs = append(errs, c.validateDurations()...)

	return append(errs, c.validateOthers()...)
}

func (c Config) validateNumbers() []FieldError {
	var errs []FieldError
	for _, n := range []struct {
		key      string
		v, lo, h int
	}{
		{"api.concurrency.list", c.API.Concurrency.List, 1, MaxConcurrency},
		{"api.concurrency.upload", c.API.Concurrency.Upload, 1, MaxConcurrency},
		{"api.concurrency.download", c.API.Concurrency.Download, 1, MaxConcurrency},
		{"api.retry.max_attempts", c.API.Retry.MaxAttempts, 1, MaxRetryAttempt},
	} {
		if n.v < n.lo || n.v > n.h {
			errs = append(errs, FieldError{Key: n.key, Kind: ErrRange, Min: strconv.Itoa(n.lo), Max: strconv.Itoa(n.h)})
		}
	}

	return errs
}

func (c Config) validateDurations() []FieldError {
	var errs []FieldError
	if c.API.Retry.MaxWait < MinRetryWait || c.API.Retry.MaxWait > MaxRetryWait {
		errs = append(errs, FieldError{
			Key: "api.retry.max_wait", Kind: ErrDurationSpan,
			Min: MinRetryWait.String(), Max: MaxRetryWait.String(),
		})
	}
	if c.Cache.TTL < Duration(time.Second) {
		errs = append(errs, FieldError{Key: "cache.ttl", Kind: ErrDurationMin, Min: "1s"})
	}
	for _, z := range []struct {
		key string
		v   Duration
		min time.Duration
	}{
		{"cache.max_stale", c.Cache.MaxStale, time.Second},
		{"cache.negative_ttl", c.Cache.NegativeTTL, time.Millisecond},
		{"mount.drain_timeout", c.Mount.DrainTimeout, time.Second},
	} {
		if z.v != 0 && z.v < Duration(z.min) {
			errs = append(errs, FieldError{Key: z.key, Kind: ErrDurationZero, Min: Duration(z.min).String()})
		}
	}

	return errs
}

func (c Config) validateOthers() []FieldError {
	var errs []FieldError
	if _, err := CheckAPIURL(c.API.BaseURL); err != nil {
		errs = append(errs, FieldError{Key: "api.base_url", Kind: ErrURL})
	}
	for _, p := range c.Mount.LocalFiles {
		switch err := checkPattern(p); {
		case errors.Is(err, errBroadPattern):
			errs = append(errs, FieldError{Key: "mount.local_files", Kind: ErrPatternBroad, Value: p})
		case err != nil:
			errs = append(errs, FieldError{Key: "mount.local_files", Kind: ErrPattern, Value: p})
		}
	}
	if c.Mount.SpoolDir != "" && !isAbs(c.Mount.SpoolDir) {
		errs = append(errs, FieldError{Key: "mount.spool_dir", Kind: ErrPath})
	}
	if _, err := ParseDrive(c.Desktop.Drive); err != nil {
		errs = append(errs, FieldError{Key: "desktop.drive", Kind: ErrDrive})
	}

	return errs
}

// isAbs reports whether p is absolute, as Windows reads it on Windows
// (C:\…, \\server\share) and as the host does elsewhere.
func isAbs(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	// A Windows path checked on another system (tests, the settings of a
	// Windows machine read elsewhere).
	return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') ||
		strings.HasPrefix(p, `\\`)
}

// errBroadPattern is a pattern of local files that matches ordinary
// documents: their content would never be sent, and would be lost at the
// unmount.
var errBroadPattern = errors.New("the pattern matches ordinary documents")

// ordinaryNames are names a pattern of local files must not match.
var ordinaryNames = []string{
	"document.docx", "rapport.pdf", "photo.jpg", "notes.txt", "tableau.xlsx", "slides.pptx",
	"archive.zip", "plan.odt", "data.csv", "readme", "contrat.doc", "image.png",
}

// checkPattern accepts a glob pattern on a file name (path.Match), matched
// without regard to case, that matches no ordinary document.
func checkPattern(p string) error {
	if p == "" || strings.ContainsAny(p, `/\`) {
		return errors.New("a pattern is matched against a name, not a path")
	}
	if _, err := path.Match(p, ""); err != nil {
		return err
	}
	for _, name := range ordinaryNames {
		if ok, _ := path.Match(strings.ToLower(p), name); ok {
			return errBroadPattern
		}
	}

	return nil
}

// ParseDrive reads Desktop.Drive: "" for auto, "X:" for a letter from D: to
// Z: ("x", "X:" and "X:\" accepted).
func ParseDrive(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, DriveAuto) {
		return "", nil
	}
	s = strings.TrimRight(strings.ToUpper(s), `:\`)
	if len(s) != 1 || s[0] < 'D' || s[0] > 'Z' {
		return "", fmt.Errorf("drive %q is neither auto nor a letter from D to Z", s)
	}

	return s + ":", nil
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

// Normalized returns c cleaned: trailing slash of the URL, blanks of the
// patterns, the letter of the drive.
func (c Config) Normalized() Config {
	if u, err := CheckAPIURL(c.API.BaseURL); err == nil {
		c.API.BaseURL = u
	}
	patterns := make([]string, 0, len(c.Mount.LocalFiles))
	for _, p := range c.Mount.LocalFiles {
		if p = strings.TrimSpace(p); p != "" {
			patterns = append(patterns, p)
		}
	}
	if len(patterns) == 1 && strings.EqualFold(patterns[0], LocalFilesNone) {
		// The sentinel of retyc-cli for no pattern at all.
		patterns = []string{}
	}
	c.Mount.LocalFiles = patterns
	c.Mount.SpoolDir = strings.TrimSpace(c.Mount.SpoolDir)
	if d, err := ParseDrive(c.Desktop.Drive); err == nil {
		if d == "" {
			d = DriveAuto
		}
		c.Desktop.Drive = d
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
const header = `# Retyc Desktop settings, edited by « Réglages » in the menu of the icon.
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
