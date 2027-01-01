package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The fields of Wails are only there once it runs: check-linux-package.sh checks the
// name that the agent really publishes.
func TestTrayProperties(t *testing.T) {
	if trayProperties(&application.SystemTray{}) != nil {
		t.Error("properties before the icon runs")
	}
	if impl, ok := reflect.TypeFor[application.SystemTray]().FieldByName("impl"); !ok ||
		impl.Type.Kind() != reflect.Interface {
		t.Error("SystemTray.impl is no more: see whether Wails can now name an icon")
	}
}

func TestTrayIconNames(t *testing.T) {
	theme := filepath.Join("..", "..", "packaging", "linux", "icons", "hicolor")
	for badge := range trayIcons {
		name := trayIconName(theme, badge)
		if name == "" {
			t.Errorf("badge %d: no icon in the packages", badge)
		}
		for _, size := range []int{16, 22, 24, 32, 48} {
			if _, err := os.Stat(filepath.Join(theme, fmt.Sprintf("%dx%d/status/%s.png", size, size, name))); err != nil {
				t.Error(err)
			}
		}
	}
	if name := trayIconName(t.TempDir(), BadgeOK); name != "" {
		t.Errorf("a name without its icon: %q", name)
	}
}
