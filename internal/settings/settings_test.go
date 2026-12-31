package settings

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMissingGivesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, Defaults()) {
		t.Fatalf("Load = %+v", c)
	}
	if c.API.BaseURL != buildinfo.ProdAPIBaseURL || !c.Desktop.Autostart || c.Desktop.Drive != DriveAuto {
		t.Fatalf("defaults = %+v", c)
	}
	if errs := Defaults().Validate(); len(errs) != 0 {
		t.Fatalf("the defaults are not valid: %v", errs)
	}
}

func TestLoadPartialKeepsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	write(t, path, `
api:
  base_url: https://api.example.test/
  concurrency:
    upload: 8
cache:
  ttl: 2m
mount:
  local_files: ["~$*", " "]
desktop:
  drive: s
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.API.BaseURL = "https://api.example.test"
	want.API.Concurrency.Upload = 8
	want.Cache.TTL = Duration(2 * time.Minute)
	want.Mount.LocalFiles = []string{"~$*"}
	want.Desktop.Drive = "S:"
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("Load = %+v\nwant %+v", c, want)
	}
}

func TestLoadRefuses(t *testing.T) {
	for name, content := range map[string]string{
		"unknown key":   "keyring:\n  enabled: true\n",
		"bad duration":  "cache:\n  ttl: 60\n",
		"out of range":  "api:\n  concurrency:\n    list: 64\n",
		"plain http":    "api:\n  base_url: http://api.example.test\n",
		"wrong type":    "mount:\n  read_only: maybe\n",
		"path pattern":  "mount:\n  local_files: [\"a/b\"]\n",
		"bad drive":     "desktop:\n  drive: C\n",
		"not yaml":      "api_url = https://x\n",
		"relative path": "mount:\n  spool_dir: spool\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			write(t, path, content)
			if _, err := Load(path); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Load = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestValidateBounds(t *testing.T) {
	c := Defaults()
	c.API.Concurrency.Download = 0
	c.API.Retry.MaxAttempts = 101
	c.API.Retry.MaxWait = Duration(11 * time.Minute)
	c.Cache.TTL = Duration(500 * time.Millisecond)
	c.Cache.MaxStale = Duration(time.Millisecond)
	c.Cache.NegativeTTL = Duration(time.Microsecond)
	c.Mount.DrainTimeout = Duration(time.Millisecond)
	c.Mount.LocalFiles = []string{"[", "ok*"}
	keys := map[string]ErrorKind{}
	for _, e := range c.Validate() {
		keys[e.Key] = e.Kind
	}
	want := map[string]ErrorKind{
		"api.concurrency.download": ErrRange, "api.retry.max_attempts": ErrRange,
		"api.retry.max_wait": ErrDurationSpan, "cache.ttl": ErrDurationMin,
		"cache.max_stale": ErrDurationZero, "cache.negative_ttl": ErrDurationZero,
		"mount.drain_timeout": ErrDurationZero, "mount.local_files": ErrPattern,
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("Validate = %v\nwant %v", keys, want)
	}
	// Zero is a value for these.
	c = Defaults()
	c.Cache.MaxStale, c.Cache.NegativeTTL, c.Mount.DrainTimeout = 0, 0, 0
	c.Mount.SpoolDir = `D:\Spool`
	if errs := c.Validate(); len(errs) != 0 {
		t.Fatalf("Validate = %v", errs)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.yaml")
	c := Defaults()
	c.API.UnsafeWrite = true
	c.API.Retry.MaxWait = Duration(90 * time.Second)
	c.Cache.MaxStale = Duration(5 * time.Minute)
	c.Mount.ReadOnly = true
	c.Mount.LocalFiles = []string{"*.tmp"}
	c.Desktop.Drive = "T:"
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path) //nolint:gosec // G304: the test's temporary directory
	for _, want := range []string{"max_wait: 1m30s", "max_stale: 5m", "ttl: 1m", "read_only: true", "T:"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the file lacks %q:\n%s", want, b)
		}
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("Load = %+v, %v\nwant %+v", got, err, c)
	}
	bad := c
	bad.API.Concurrency.List = 0
	if err := Save(path, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Save of invalid settings = %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("Save left %v", entries)
	}
}

func TestMigrate(t *testing.T) {
	p := Paths{Root: t.TempDir()}
	if ok, err := Migrate(p); ok || err != nil {
		t.Fatalf("Migrate without old file = %v, %v", ok, err)
	}
	write(t, p.LegacyConfig(), "# dev\napi_url = https://api.example.test/\nautostart=false\n")
	ok, err := Migrate(p)
	if !ok || err != nil {
		t.Fatalf("Migrate = %v, %v", ok, err)
	}
	c, err := Load(p.Config())
	if err != nil || c.API.BaseURL != "https://api.example.test" || c.Desktop.Autostart {
		t.Fatalf("migrated = %+v, %v", c, err)
	}
	if _, err := os.Stat(p.LegacyConfig() + ".old"); err != nil {
		t.Fatalf("the old file is not kept: %v", err)
	}
	// Once only: the YAML file wins.
	write(t, p.LegacyConfig(), "api_url = https://other.test\n")
	if ok, _ := Migrate(p); ok {
		t.Fatal("migrated over an existing YAML file")
	}

	q := Paths{Root: t.TempDir()}
	write(t, q.LegacyConfig(), "proxy = x\n")
	if _, err := Migrate(q); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Migrate of a bad old file = %v", err)
	}
}

func TestParseDrive(t *testing.T) {
	for in, want := range map[string]string{"": "", "Auto": "", "r": "R:", "R:": "R:", `z:\`: "Z:"} {
		if got, err := ParseDrive(in); err != nil || got != want {
			t.Errorf("ParseDrive(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"C", "A:", "RR", "1"} {
		if _, err := ParseDrive(in); err == nil {
			t.Errorf("ParseDrive(%q) accepted", in)
		}
	}
}

func TestState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if st := LoadState(path); st.LastDrive != "" {
		t.Fatalf("LoadState = %+v", st)
	}
	if err := SaveState(path, State{LastDrive: "S:"}); err != nil {
		t.Fatal(err)
	}
	if st := LoadState(path); st.LastDrive != "S:" {
		t.Fatalf("LoadState = %+v", st)
	}
	write(t, path, `{"last_drive":"C:"}`)
	if st := LoadState(path); st.LastDrive != "" {
		t.Fatalf("a bad letter was kept: %+v", st)
	}
}

func TestDurationString(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Minute: "1m", 90 * time.Second: "1m30s", time.Hour: "1h", 0: "0s", time.Millisecond: "1ms",
	} {
		if got := Duration(d).String(); got != want {
			t.Errorf("%v = %q, want %q", d, got, want)
		}
	}
	if d, err := ParseDuration("0"); err != nil || d != 0 {
		t.Fatalf("ParseDuration(0) = %v, %v", d, err)
	}
}

func TestPaths(t *testing.T) {
	p := Paths{Root: filepath.Join("x", "Retyc")}
	for _, got := range []string{p.Config(), p.LegacyConfig(), p.State(), p.Vault(), p.Logs(), p.Spool(), p.WebView()} {
		if filepath.Dir(got) != p.Root {
			t.Fatalf("%s is not under %s", got, p.Root)
		}
	}
}

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "config.yaml"), Defaults())
	c := s.Get()
	c.Mount.LocalFiles[0] = "changed"
	if s.Get().Mount.LocalFiles[0] == "changed" {
		t.Fatal("Get shares the list of the store")
	}
	c = Defaults()
	c.API.Concurrency.List = 0
	if err := s.Save(c); !errors.Is(err, ErrInvalid) || s.Get().API.Concurrency.List != 4 {
		t.Fatalf("Save of invalid settings = %v, in force %+v", err, s.Get().API.Concurrency)
	}
	c.API.Concurrency.List = 8
	if err := s.Save(c); err != nil || s.Get().API.Concurrency.List != 8 {
		t.Fatalf("Save = %v", err)
	}
	if got, err := Load(filepath.Join(dir, "config.yaml")); err != nil || got.API.Concurrency.List != 8 {
		t.Fatalf("Load = %+v, %v", got.API.Concurrency, err)
	}

	d := NewDrives(filepath.Join(dir, "state.json"))
	d.SetLastDrive("S:")
	if got := NewDrives(filepath.Join(dir, "state.json")).LastDrive(); got != "S:" {
		t.Fatalf("LastDrive = %q", got)
	}
}

func TestCheckSpoolDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "spool")
	if err := CheckSpoolDir(dir); err != nil {
		t.Fatalf("CheckSpoolDir of a missing directory = %v", err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("not created: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("the probe was left: %v", entries)
	}
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "x")
	err := CheckSpoolDir(file)
	if !errors.Is(err, ErrSpoolDir) || strings.Contains(err.Error(), filepath.Dir(file)) {
		t.Fatalf("CheckSpoolDir of a file = %v (no full path wanted)", err)
	}
}

func TestPurgeSpool(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "retyc-spool-123"), "plaintext")
	write(t, filepath.Join(dir, "keep.txt"), "x")
	if n := PurgeSpool(dir); n != 1 {
		t.Fatalf("PurgeSpool = %d", n)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != "keep.txt" {
		t.Fatalf("left %v", entries)
	}
	if n := PurgeSpool(filepath.Join(dir, "missing")); n != 0 {
		t.Fatalf("PurgeSpool of a missing directory = %d", n)
	}
}

func TestLocalFilesPatterns(t *testing.T) {
	for _, p := range []string{"*", "*.*", "*.docx", "*.PDF", "*.txt", "r*"} {
		c := Defaults()
		c.Mount.LocalFiles = []string{p}
		errs := c.Validate()
		if len(errs) != 1 || errs[0].Kind != ErrPatternBroad {
			t.Errorf("pattern %q: %v", p, errs)
		}
	}
	for _, p := range []string{".*.swp", "*~", "*.tmp", "~$*", "4913"} {
		c := Defaults()
		c.Mount.LocalFiles = []string{p}
		if errs := c.Validate(); len(errs) != 0 {
			t.Errorf("pattern %q refused: %v", p, errs)
		}
	}
	c := Defaults()
	c.Mount.LocalFiles = []string{" None "}
	if got := c.Normalized().Mount.LocalFiles; got == nil || len(got) != 0 {
		t.Fatalf("none = %#v", got)
	}
}

func TestEmptyLocalFilesSurvivesSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	c := Defaults()
	c.Mount.LocalFiles = []string{}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got.Mount.LocalFiles) != 0 {
		t.Fatalf("Load = %v, %v; an empty list must not fall back to the defaults", got.Mount.LocalFiles, err)
	}
}

func TestErrorsCarryNoPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "config.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(filepath.Join(dir, "config.yaml")); err == nil || strings.Contains(err.Error(), dir) {
		t.Fatalf("Load = %v", err)
	}
}

// A password in a refused API URL must not reach the log or the error box.
func TestAPIURLNeverQuoted(t *testing.T) {
	for _, raw := range []string{
		"https://bob:hunter2@api.test", "http://bob:hunter2@api.test", "https://api.test/?k=hunter2",
		"hunter2", "https://bob:hunter2@ api.test/%",
	} {
		if _, err := CheckAPIURL(raw); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("CheckAPIURL = %v", err)
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "config.yaml")
		write(t, path, "api:\n  base_url: \""+raw+"\"\n")
		if _, err := Load(path); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("Load = %v", err)
		}
		p := Paths{Root: t.TempDir()}
		write(t, p.LegacyConfig(), "api_url = "+raw+"\n")
		if _, err := Migrate(p); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("Migrate = %v", err)
		}
	}
}
