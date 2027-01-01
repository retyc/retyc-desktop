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
	c.API.BaseURL = "https://api.example.test"
	c.API.Concurrency.Upload = 9
	c.API.Retry.MaxWait = settings.Duration(90 * time.Second)
	got, errs := ParseForm(settings.Defaults(), FormValues(c))
	if len(errs) != 0 || !reflect.DeepEqual(got, c) {
		t.Fatalf("ParseForm(FormValues) = %+v, %v\nwant %+v", got, errs, c)
	}
}

func TestFormFieldsCoverTheValues(t *testing.T) {
	form := NewSettingsForm(settings.Defaults())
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

func TestFormFields(t *testing.T) {
	form := NewSettingsForm(settings.Defaults())
	keys := []string{}
	for _, f := range form.Fields {
		keys = append(keys, f.Key)
	}
	want := "desktop.autostart,desktop.update_check,desktop.explorer_menu,api.concurrency.upload," +
		"api.concurrency.download,api.retry.max_wait,api.retry.max_attempts,api.base_url"
	if got := strings.Join(keys, ","); got != want {
		t.Errorf("fields = %s\nwant %s", got, want)
	}
	sections := []string{}
	for _, s := range form.Sections {
		sections = append(sections, s.ID)
	}
	if got := strings.Join(sections, ","); got != "general,network,advanced" {
		t.Errorf("sections = %s", got)
	}
}

func TestParseFormErrors(t *testing.T) {
	values := FormValues(settings.Defaults())
	values["api.concurrency.upload"] = "beaucoup"
	values["api.retry.max_wait"] = "20m"
	values["api.concurrency.download"] = "64"
	values["api.base_url"] = "http://api.example.test"
	_, errs := ParseForm(settings.Defaults(), values)
	want := map[string]string{
		"api.concurrency.upload":   "nombre entier",
		"api.concurrency.download": "entre 1 et 32",
		"api.retry.max_wait":       "entre 1s et 10m",
		"api.base_url":             "https://",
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
		settings.ErrRange, settings.ErrDurationSpan, settings.ErrNotDuration, settings.ErrNotNumber, settings.ErrURL,
	} {
		if fieldErrorText(settings.FieldError{Kind: k}) == "Valeur invalide." {
			t.Errorf("kind %q has no text", k)
		}
	}
}

func TestChanges(t *testing.T) {
	old := settings.Defaults()
	c := old
	c.API.Concurrency.Download = 8
	if ch := Changes(old, c); ch != (Change{}) {
		t.Fatalf("live settings ask for more: %+v", ch)
	}
	c = old
	c.API.BaseURL = "https://api.example.test"
	c.Desktop.Autostart = false
	c.Desktop.ExplorerMenu = false
	c.Desktop.UpdateCheck = false
	if ch := Changes(old, c); !ch.Relogin || !ch.Autostart || !ch.ExplorerMenu || !ch.UpdateCheck {
		t.Fatalf("Changes = %+v", ch)
	}
}

// The menu of Explorer is a setting of Windows only; what the form leaves out
// keeps its value.
func TestFormForOS(t *testing.T) {
	base := settings.Defaults()
	base.Desktop.ExplorerMenu = true
	form := NewSettingsForm(base)
	if got := form.ForOS("windows"); !reflect.DeepEqual(got, form) {
		t.Errorf("the form of Windows lost something: %+v", got)
	}
	mac := form.ForOS("darwin")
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
