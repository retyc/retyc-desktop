package ui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/retyc/retyc-desktop/internal/settings"
)

func TestFormRoundTrip(t *testing.T) {
	c := settings.Defaults()
	c.Mount.LocalFiles = []string{"~$*", "*.tmp"}
	c.Desktop.Drive = "S:"
	c.Cache.MaxStale = settings.Duration(90 * time.Second)
	got, errs := ParseForm(settings.Defaults(), FormValues(c))
	if len(errs) != 0 || !reflect.DeepEqual(got, c) {
		t.Fatalf("ParseForm(FormValues) = %+v, %v\nwant %+v", got, errs, c)
	}
}

func TestFormFieldsCoverTheValues(t *testing.T) {
	form := NewSettingsForm(settings.Defaults(), `C:\Users\u\AppData\Local\Retyc\spool`)
	sections := map[string]bool{}
	for _, s := range form.Sections {
		sections[s.ID] = true
	}
	seen := map[string]bool{}
	for _, f := range form.Fields {
		if _, ok := form.Values[f.Key]; !ok {
			t.Errorf("field %s has no value", f.Key)
		}
		if !sections[f.Section] || f.Label == "" {
			t.Errorf("field %s: section %q, label %q", f.Key, f.Section, f.Label)
		}
		seen[f.Key] = true
	}
	for key := range form.Values {
		if !seen[key] {
			t.Errorf("value %s has no field", key)
		}
	}
}

func TestFormWithoutMount(t *testing.T) {
	c := settings.Defaults()
	c.Desktop.Drive = "S:"
	c.Mount.ReadOnly = true
	c.Mount.SpoolDir = `D:\Retyc\envois`
	c.Mount.LocalFiles = []string{"*.tmp"}
	c.Mount.DrainTimeout = settings.Duration(time.Minute)
	c.Cache.TTL = settings.Duration(5 * time.Minute)
	c.API.UnsafeWrite = true
	c.API.Concurrency.List = 7
	form := NewSettingsForm(c, `C:\spool`).WithoutMount()

	keys := []string{}
	for _, f := range form.Fields {
		keys = append(keys, f.Key)
		if _, ok := form.Values[f.Key]; !ok {
			t.Errorf("field %s has no value", f.Key)
		}
		for _, text := range []string{f.Label, f.Hint} {
			if low := strings.ToLower(text); strings.Contains(low, "lecteur") || strings.Contains(low, "passphrase") {
				t.Errorf("field %s: %q", f.Key, text)
			}
		}
	}
	want := "desktop.autostart,desktop.explorer_menu,api.concurrency.upload,api.concurrency.download," +
		"api.retry.max_wait,api.retry.max_attempts,api.base_url"
	if got := strings.Join(keys, ","); got != want {
		t.Errorf("fields = %s\nwant %s", got, want)
	}
	if len(form.Values) != len(keys) || len(form.Defaults) != len(keys) {
		t.Errorf("values = %v, defaults = %v", form.Values, form.Defaults)
	}
	sections := []string{}
	for _, s := range form.Sections {
		sections = append(sections, s.ID)
	}
	if got := strings.Join(sections, ","); got != "general,network,advanced" {
		t.Errorf("sections = %s", got)
	}

	// A save, even of the default values, keeps the settings left out.
	for name, values := range map[string]map[string]string{"values": form.Values, "defaults": form.Defaults} {
		values["api.concurrency.upload"] = "9"
		got, errs := ParseForm(c, values)
		expected := c
		expected.API.Concurrency.Upload = 9
		if len(errs) != 0 || !reflect.DeepEqual(got, expected) {
			t.Errorf("save of the %s = %+v, %v\nwant %+v", name, got, errs, expected)
		}
	}
}

func TestParseFormErrors(t *testing.T) {
	values := FormValues(settings.Defaults())
	values["api.concurrency.list"] = "64"
	values["api.concurrency.upload"] = "beaucoup"
	values["cache.ttl"] = "60"
	values["api.retry.max_wait"] = "20m"
	values["mount.local_files"] = ".*.swp\nsub/dir\n"
	values["desktop.drive"] = "C"
	values["api.base_url"] = "http://api.example.test"
	values["mount.spool_dir"] = "relative"
	_, errs := ParseForm(settings.Defaults(), values)
	want := map[string]string{
		"api.concurrency.list":   "entre 1 et 32",
		"api.concurrency.upload": "nombre entier",
		"cache.ttl":              "unité",
		"api.retry.max_wait":     "entre 1s et 10m",
		"mount.local_files":      "sub/dir",
		"desktop.drive":          "D: à Z:",
		"api.base_url":           "https://",
		"mount.spool_dir":        "chemin complet",
	}
	if len(errs) != len(want) {
		t.Errorf("errors = %v", errs)
	}
	for key, part := range want {
		if !strings.Contains(errs[key], part) {
			t.Errorf("%s: %q, want it to say %q", key, errs[key], part)
		}
	}
}

func TestEveryErrorKindIsWorded(t *testing.T) {
	for _, k := range []settings.ErrorKind{
		settings.ErrRange, settings.ErrDurationMin, settings.ErrDurationZero, settings.ErrDurationSpan,
		settings.ErrNotDuration, settings.ErrNotNumber, settings.ErrURL, settings.ErrPattern,
		settings.ErrDrive, settings.ErrPath,
	} {
		if fieldErrorText(settings.FieldError{Kind: k}) == "Valeur invalide." {
			t.Errorf("kind %q has no text", k)
		}
	}
}

func TestChanges(t *testing.T) {
	old := settings.Defaults()
	c := old
	c.Mount.DrainTimeout = 0
	c.API.Concurrency.Download = 8
	if ch := Changes(old, c); ch.Remount || ch.Relogin || ch.Autostart || ch.ExplorerMenu {
		t.Fatalf("live settings ask for a remount: %+v", ch)
	}
	c.Mount.LocalFiles = []string{"*.tmp"}
	if ch := Changes(old, c); !ch.Remount {
		t.Fatal("local files apply at the next mount")
	}
	c = old
	c.API.BaseURL = "https://api.example.test"
	c.Desktop.Autostart = false
	c.Desktop.ExplorerMenu = false
	if ch := Changes(old, c); !ch.Relogin || !ch.Autostart || !ch.ExplorerMenu || ch.Remount {
		t.Fatalf("Changes = %+v", ch)
	}
}

// The menu of Explorer is a setting of Windows only; what the form leaves out
// keeps its value.
func TestFormForOS(t *testing.T) {
	base := settings.Defaults()
	base.Desktop.ExplorerMenu = true
	form := NewSettingsForm(base, "")
	if got := form.ForOS("windows"); !reflect.DeepEqual(got, form) {
		t.Errorf("the form of Windows lost something: %+v", got)
	}
	mac := form.ForOS("darwin").WithoutMount()
	if _, ok := mac.Values["desktop.explorer_menu"]; ok || mac.Fields[0].Key != "desktop.autostart" {
		t.Errorf("fields of macOS: %+v", mac.Fields)
	}
	for _, f := range mac.Fields {
		if f.Key == "desktop.explorer_menu" {
			t.Error("the menu of Explorer is shown on macOS")
		}
	}
	if c, errs := ParseForm(base, mac.Values); len(errs) != 0 || !c.Desktop.ExplorerMenu {
		t.Errorf("saving the form of macOS: %+v, %v", c.Desktop, errs)
	}
}
