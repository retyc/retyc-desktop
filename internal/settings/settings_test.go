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
	if c.API.BaseURL != buildinfo.ProdAPIBaseURL || !c.Desktop.Autostart {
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
desktop:
  explorer_menu: false
`)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.API.BaseURL = "https://api.example.test"
	want.API.Concurrency.Upload = 8
	want.Desktop.ExplorerMenu = false
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("Load = %+v\nwant %+v", c, want)
	}
}

func TestLoadRefuses(t *testing.T) {
	for name, content := range map[string]string{
		"unknown key":  "keyring:\n  enabled: true\n",
		"bad duration": "api:\n  retry:\n    max_wait: 60\n",
		"out of range": "api:\n  concurrency:\n    upload: 64\n",
		"plain http":   "api:\n  base_url: http://api.example.test\n",
		"wrong type":   "desktop:\n  autostart: maybe\n",
		"not yaml":     "api_url = https://x\n",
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
	keys := map[string]ErrorKind{}
	for _, e := range c.Validate() {
		keys[e.Key] = e.Kind
	}
	want := map[string]ErrorKind{
		"api.concurrency.download": ErrRange, "api.retry.max_attempts": ErrRange,
		"api.retry.max_wait": ErrDurationSpan,
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("Validate = %v\nwant %v", keys, want)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.yaml")
	c := Defaults()
	c.API.Retry.MaxWait = Duration(90 * time.Second)
	c.API.Concurrency.Upload = 16
	c.Desktop.Autostart = false
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path) //nolint:gosec // G304: the test's temporary directory
	for _, want := range []string{"max_wait: 1m30s", "upload: 16", "autostart: false"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the file lacks %q:\n%s", want, b)
		}
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("Load = %+v, %v\nwant %+v", got, err, c)
	}
	bad := c
	bad.API.Concurrency.Upload = 0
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
	for _, got := range []string{p.Config(), p.LegacyConfig(), p.Vault(), p.Logs(), p.WebView()} {
		if filepath.Dir(got) != p.Root {
			t.Fatalf("%s is not under %s", got, p.Root)
		}
	}
}

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(filepath.Join(dir, "config.yaml"), Defaults())
	c := s.Get()
	c.API.Concurrency.Upload = 0
	if err := s.Save(c); !errors.Is(err, ErrInvalid) || s.Get().API.Concurrency.Upload != 4 {
		t.Fatalf("Save of invalid settings = %v, in force %+v", err, s.Get().API.Concurrency)
	}
	c.API.Concurrency.Upload = 8
	if err := s.Save(c); err != nil || s.Get().API.Concurrency.Upload != 8 {
		t.Fatalf("Save = %v", err)
	}
	if got, err := Load(filepath.Join(dir, "config.yaml")); err != nil || got.API.Concurrency.Upload != 8 {
		t.Fatalf("Load = %+v, %v", got.API.Concurrency, err)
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
