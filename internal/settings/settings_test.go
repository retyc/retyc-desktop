package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/retyc/retyc-desktop/internal/buildinfo"
)

func TestLoadMissingGivesDefaults(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "config"))
	if err != nil {
		t.Fatal(err)
	}
	if s.APIURL != buildinfo.ProdAPIBaseURL || !s.Autostart {
		t.Fatalf("defaults = %+v", s)
	}
}

func TestLoad(t *testing.T) {
	cases := []struct {
		name, content string
		want          Settings
		wantErr       string
	}{
		{
			name:    "dev API",
			content: "# dev\n\napi_url = https://api.example.test/\nautostart=false\n",
			want:    Settings{APIURL: "https://api.example.test", Autostart: false},
		},
		{
			name:    "localhost http",
			content: "api_url = http://localhost:8000",
			want:    Settings{APIURL: "http://localhost:8000", Autostart: true},
		},
		{name: "plain http", content: "api_url = http://api.example.test", wantErr: "must be https"},
		{name: "not a URL", content: "api_url = nope", wantErr: "not a URL"},
		{name: "unknown key", content: "proxy = x", wantErr: "unknown key"},
		{name: "no equal", content: "api_url", wantErr: "line 1"},
		{name: "bad bool", content: "autostart = maybe", wantErr: "autostart"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}

				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("Load = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestPaths(t *testing.T) {
	p := Paths{Root: filepath.Join("x", "Retyc")}
	for _, got := range []string{p.Config(), p.Vault(), p.Logs(), p.WebView()} {
		if filepath.Dir(got) != p.Root {
			t.Fatalf("%s is not under %s", got, p.Root)
		}
	}
}
