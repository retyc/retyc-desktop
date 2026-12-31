package ui

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/retyc/retyc-desktop/internal/settings"
)

// FieldKind is how the page edits a setting.
type FieldKind string

// The kinds of fields.
const (
	KindBool     FieldKind = "bool"
	KindNumber   FieldKind = "number"
	KindDuration FieldKind = "duration"
	KindDrive    FieldKind = "drive"
	KindPath     FieldKind = "path"
	KindList     FieldKind = "list"
	KindURL      FieldKind = "url"
)

// FieldSpec describes a field of the settings screen (texts in view.go).
type FieldSpec struct {
	Key     string    `json:"key"`
	Section string    `json:"section"`
	Kind    FieldKind `json:"kind"`
	Label   string    `json:"label"`
	Hint    string    `json:"hint,omitempty"`
	// Warning is shown while a boolean is on.
	Warning     string `json:"warning,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Min         int    `json:"min,omitempty"`
	Max         int    `json:"max,omitempty"`
	// mountOnly: the setting only concerns the drive (WithoutMount).
	mountOnly bool
	// windowsOnly: the setting only exists on Windows (ForOS).
	windowsOnly bool
}

// SectionSpec is a group of fields.
type SectionSpec struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Collapsed starts folded (Avancé).
	Collapsed bool `json:"collapsed"`
}

// SettingsForm is what the settings screen edits: every value as text.
type SettingsForm struct {
	Sections []SectionSpec     `json:"sections"`
	Fields   []FieldSpec       `json:"fields"`
	Values   map[string]string `json:"values"`
	Defaults map[string]string `json:"defaults"`
	Labels   FormLabels        `json:"labels"`
}

// FormLabels are the texts of the settings screen that are not of a field.
type FormLabels struct {
	Title, Save, Cancel, Defaults, Browse, AddPattern, Remove, OpenLogs, Remount string
	Later, ConfirmRelogin, DriveAuto, Default                                    string
}

// SaveResult is the outcome of a save of the settings screen.
type SaveResult struct {
	// Errors are the messages of the fields that are not valid, by key:
	// nothing was saved.
	Errors map[string]string `json:"errors,omitempty"`
	// Confirm is set when the save needs a confirmation first (a change of
	// API, which logs out); nothing was saved.
	Confirm string `json:"confirm,omitempty"`
	// Saved: the settings are saved and in force.
	Saved bool `json:"saved"`
	// Notice says what the save did; Remount offers to mount again now.
	Notice  string `json:"notice,omitempty"`
	Remount bool   `json:"remount"`
	// Error is a failure of the save itself.
	Error string `json:"error,omitempty"`
}

// FormValues returns c as the texts of the form.
func FormValues(c settings.Config) map[string]string {
	b := strconv.FormatBool
	i := strconv.Itoa
	drive := c.Desktop.Drive
	if d, err := settings.ParseDrive(drive); err == nil && d == "" {
		drive = settings.DriveAuto
	}

	return map[string]string{
		"desktop.autostart":        b(c.Desktop.Autostart),
		"desktop.explorer_menu":    b(c.Desktop.ExplorerMenu),
		"desktop.drive":            drive,
		"mount.read_only":          b(c.Mount.ReadOnly),
		"api.concurrency.list":     i(c.API.Concurrency.List),
		"api.concurrency.upload":   i(c.API.Concurrency.Upload),
		"api.concurrency.download": i(c.API.Concurrency.Download),
		"api.retry.max_wait":       c.API.Retry.MaxWait.String(),
		"api.retry.max_attempts":   i(c.API.Retry.MaxAttempts),
		"api.unsafe_write":         b(c.API.UnsafeWrite),
		"cache.ttl":                c.Cache.TTL.String(),
		"cache.max_stale":          c.Cache.MaxStale.String(),
		"cache.negative_ttl":       c.Cache.NegativeTTL.String(),
		"mount.spool_dir":          c.Mount.SpoolDir,
		"mount.drain_timeout":      c.Mount.DrainTimeout.String(),
		"mount.local_files":        strings.Join(c.Mount.LocalFiles, "\n"),
		"api.base_url":             c.API.BaseURL,
	}
}

// formParser reads the texts of the form into a Config, recording the
// fields that do not parse.
type formParser struct {
	values map[string]string
	errs   map[string]string
}

func (p *formParser) text(key string) string { return strings.TrimSpace(p.values[key]) }

func (p *formParser) boolean(key string, dst *bool) {
	if v, ok := p.values[key]; ok {
		*dst = v == "true"
	}
}

func (p *formParser) number(key string, dst *int) {
	v, ok := p.values[key]
	if !ok {
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		p.errs[key] = fieldErrorText(settings.FieldError{Key: key, Kind: settings.ErrNotNumber})

		return
	}
	*dst = n
}

func (p *formParser) duration(key string, dst *settings.Duration) {
	v, ok := p.values[key]
	if !ok {
		return
	}
	d, err := settings.ParseDuration(v)
	if err != nil {
		p.errs[key] = fieldErrorText(settings.FieldError{Key: key, Kind: settings.ErrNotDuration})

		return
	}
	*dst = d
}

// ParseForm reads the form over base (the settings in force): a key the
// form leaves out keeps its value. It returns the messages of the fields
// that are not valid, by key; none means c is valid.
func ParseForm(base settings.Config, values map[string]string) (settings.Config, map[string]string) {
	c := base
	p := &formParser{values: values, errs: map[string]string{}}
	p.boolean("desktop.autostart", &c.Desktop.Autostart)
	p.boolean("desktop.explorer_menu", &c.Desktop.ExplorerMenu)
	if _, ok := values["desktop.drive"]; ok {
		c.Desktop.Drive = p.text("desktop.drive")
	}
	p.boolean("mount.read_only", &c.Mount.ReadOnly)
	p.number("api.concurrency.list", &c.API.Concurrency.List)
	p.number("api.concurrency.upload", &c.API.Concurrency.Upload)
	p.number("api.concurrency.download", &c.API.Concurrency.Download)
	p.duration("api.retry.max_wait", &c.API.Retry.MaxWait)
	p.number("api.retry.max_attempts", &c.API.Retry.MaxAttempts)
	p.boolean("api.unsafe_write", &c.API.UnsafeWrite)
	p.duration("cache.ttl", &c.Cache.TTL)
	p.duration("cache.max_stale", &c.Cache.MaxStale)
	p.duration("cache.negative_ttl", &c.Cache.NegativeTTL)
	if _, ok := values["mount.spool_dir"]; ok {
		c.Mount.SpoolDir = p.text("mount.spool_dir")
	}
	p.duration("mount.drain_timeout", &c.Mount.DrainTimeout)
	if v, ok := values["mount.local_files"]; ok {
		c.Mount.LocalFiles = strings.Split(v, "\n")
	}
	if _, ok := values["api.base_url"]; ok {
		c.API.BaseURL = p.text("api.base_url")
	}
	c = c.Normalized()
	for _, fe := range c.Validate() {
		if _, taken := p.errs[fe.Key]; !taken {
			p.errs[fe.Key] = fieldErrorText(fe)
		}
	}

	return c, p.errs
}

// Change is what a save changes, beyond the file.
type Change struct {
	// Relogin: the API changes, which logs out.
	Relogin bool
	// Remount: a setting read at the mount changed.
	Remount bool
	// Autostart: the launch at session start changed.
	Autostart bool
	// ExplorerMenu: the item of the menu of Explorer is added or removed.
	ExplorerMenu bool
}

// Changes compares the settings in force with the ones saved.
func Changes(old, c settings.Config) Change {
	o, n := old.Normalized(), c.Normalized()
	mountOf := func(c settings.Config) any {
		return []any{
			c.API.UnsafeWrite, c.API.Retry, c.API.Concurrency.List, c.API.Concurrency.Upload,
			c.Cache, c.Mount.ReadOnly, c.Mount.LocalFiles, c.Mount.SpoolDir, c.Desktop.Drive,
		}
	}

	return Change{
		Relogin:   o.API.BaseURL != n.API.BaseURL,
		Remount:   !reflect.DeepEqual(mountOf(o), mountOf(n)),
		Autostart: o.Desktop.Autostart != n.Desktop.Autostart,

		ExplorerMenu: o.Desktop.ExplorerMenu != n.Desktop.ExplorerMenu,
	}
}

// NewSettingsForm returns the form of c.
func NewSettingsForm(c settings.Config, defaultSpool string) SettingsForm {
	return SettingsForm{
		Sections: settingsSections(),
		Fields:   settingsFields(defaultSpool),
		Values:   FormValues(c),
		Defaults: FormValues(settings.Defaults()),
		Labels:   settingsLabels(),
	}
}

// WithoutMount returns the form without what only concerns the drive: the
// fields, their values, and the sections left empty. ParseForm keeps the
// settings the form leaves out.
func (f SettingsForm) WithoutMount() SettingsForm {
	return f.keep(func(field *FieldSpec) bool {
		if field.Key == "api.base_url" {
			field.Hint = hintAPINoMount.String()
		}

		return !field.mountOnly
	})
}

// ForOS returns the form without what the system goos does not have.
func (f SettingsForm) ForOS(goos string) SettingsForm {
	return f.keep(func(field *FieldSpec) bool { return goos == "windows" || !field.windowsOnly })
}

// keep returns the form with the fields that wanted accepts, which may change
// them, their values, and the sections that still have one.
func (f SettingsForm) keep(wanted func(*FieldSpec) bool) SettingsForm {
	fields := make([]FieldSpec, 0, len(f.Fields))
	values, defaults := map[string]string{}, map[string]string{}
	used := map[string]bool{}
	for _, field := range f.Fields {
		if !wanted(&field) {
			continue
		}
		fields = append(fields, field)
		values[field.Key], defaults[field.Key] = f.Values[field.Key], f.Defaults[field.Key]
		used[field.Section] = true
	}
	sections := make([]SectionSpec, 0, len(f.Sections))
	for _, section := range f.Sections {
		if used[section.ID] {
			sections = append(sections, section)
		}
	}
	f.Sections, f.Fields, f.Values, f.Defaults = sections, fields, values, defaults

	return f
}
