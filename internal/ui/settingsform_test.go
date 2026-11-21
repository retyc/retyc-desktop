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
	if ch := Changes(old, c); ch.Remount || ch.Relogin || ch.Autostart {
		t.Fatalf("live settings ask for a remount: %+v", ch)
	}
	c.Mount.LocalFiles = []string{"*.tmp"}
	if ch := Changes(old, c); !ch.Remount {
		t.Fatal("local files apply at the next mount")
	}
	c = old
	c.API.BaseURL = "https://api.example.test"
	c.Desktop.Autostart = false
	if ch := Changes(old, c); !ch.Relogin || !ch.Autostart || ch.Remount {
		t.Fatalf("Changes = %+v", ch)
	}
}
