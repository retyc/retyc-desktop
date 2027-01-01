package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"1.3.0", "1.2.9", true},
		{"1.10.0", "1.9.0", true},
		{"2.0.0", "1.9.9", true},
		{"1.2.3", "1.2.3", false},
		{"1.2.3", "1.2.4", false},
		{"1.2.3", "1.3.0-rc1", false},
		{"1.2.3", "1.2.3-rc1", true},
		{"1.2.3", "1.2.3-rc.2", true},
		{"1.2.3-rc2", "1.2.2", false},
		{"1.2.3", "dev", false},
		{"1.2.3", "0706f1b", false},
		{"1.2.3", "1.2.0-3-gabc1234", false},
		{"1.2.3", "1.2.0-dirty", false},
		{"1.2.3", "0.0.0+abc", false},
		{"", "1.2.3", false},
	} {
		if got := newer(c.latest, c.current); got != c.want {
			t.Errorf("newer(%q, %q) = %t", c.latest, c.current, got)
		}
	}
}

// github is a fake of the releases.
type github struct {
	location string // of releases/latest, after the address of the server
	absolute bool   // location is a whole address
	status   int    // of releases/latest
	files    int    // the status of the checksums
	requests atomic.Int32
}

func (g *github) RoundTrip(req *http.Request) (*http.Response, error) {
	g.requests.Add(1)
	w := httptest.NewRecorder()
	switch {
	case req.Method != http.MethodHead:
		w.WriteHeader(http.StatusMethodNotAllowed)
	case req.URL.Path == releasesPath+"/latest":
		switch {
		case g.absolute:
			w.Header().Set("Location", g.location)
		case g.location != "":
			w.Header().Set("Location", baseURL+g.location)
		}
		w.WriteHeader(g.status)
	case req.URL.Path == releasesPath+"/download/v1.3.0/"+checksumsFile:
		w.WriteHeader(g.files)
	default:
		w.WriteHeader(http.StatusTeapot)
	}
	resp := w.Result()
	resp.Request = req

	return resp, nil
}

func published() *github {
	return &github{location: releasesPath + "/tag/v1.3.0", status: http.StatusFound, files: http.StatusFound}
}

func checker(t *testing.T, g http.RoundTripper, version string) *Checker {
	t.Helper()

	return New(Options{
		Version: version, Client: &http.Client{Transport: g}, Enabled: func() bool { return true },
		StatePath: filepath.Join(t.TempDir(), "update.json"), Logf: t.Logf,
	})
}

func TestFind(t *testing.T) {
	for name, c := range map[string]struct {
		change  func(*github)
		version string
		want    string
		fails   bool
	}{
		"newer":             {version: "1.2.0", want: "1.3.0"},
		"release candidate": {version: "1.3.0-rc1", want: "1.3.0"},
		"same":              {version: "1.3.0"},
		"older":             {version: "1.4.0"},
		"no stable release": {change: func(g *github) { g.location = releasesPath }, version: "1.2.0"},
		"files to come":     {change: func(g *github) { g.files = 404 }, version: "1.2.0", fails: true},
		"files refused":     {change: func(g *github) { g.files = 500 }, version: "1.2.0", fails: true},
		"bad tag":           {change: func(g *github) { g.location += "/../x" }, version: "1.2.0", fails: true},
		"pre-release":       {change: func(g *github) { g.location += "-rc1" }, version: "1.2.0", fails: true},
		"other repository": {
			change: func(g *github) { g.location = "/evil/retyc-desktop/releases/tag/v1.3.0" }, version: "1.2.0", fails: true,
		},
		"other server": {
			change: func(g *github) {
				g.absolute, g.location = true, "https://evil.test"+releasesPath+"/tag/v1.3.0"
			}, version: "1.2.0", fails: true,
		},
		"no location":  {change: func(g *github) { g.location = "" }, version: "1.2.0", fails: true},
		"not found":    {change: func(g *github) { g.status = 404 }, version: "1.2.0", fails: true},
		"rate limited": {change: func(g *github) { g.status = 429 }, version: "1.2.0", fails: true},
		"broken":       {change: func(g *github) { g.status = 500 }, version: "1.2.0", fails: true},
		"a page":       {change: func(g *github) { g.status = 200 }, version: "1.2.0", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			g := published()
			if c.change != nil {
				c.change(g)
			}
			got, err := checker(t, g, c.version).find(t.Context())
			if got != c.want || (err != nil) != c.fails {
				t.Errorf("find = %q, %v", got, err)
			}
		})
	}
}

func TestPage(t *testing.T) {
	c := checker(t, published(), "1.2.0")
	if got := c.Page(); got != "https://github.com/retyc/retyc-desktop/releases/latest" {
		t.Errorf("Page = %q", got)
	}
	c.step(t.Context())
	if got := c.Page(); got != "https://github.com/retyc/retyc-desktop/releases/tag/v1.3.0" {
		t.Errorf("Page = %q", got)
	}
}

// The user is told once of a version, whatever the restarts.
func TestToldOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update.json")
	start := func() (told []bool) {
		c := checker(t, published(), "1.2.0")
		c.opts.StatePath = path
		c.Listen(func(version string, tell bool) {
			if version != "1.3.0" {
				t.Errorf("version = %q", version)
			}
			told = append(told, tell)
		})
		c.step(t.Context())

		return told
	}
	if got := start(); len(got) != 1 || !got[0] {
		t.Errorf("first start: %v", got)
	}
	if got := start(); len(got) != 1 || got[0] {
		t.Errorf("second start: %v", got)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(); len(got) != 1 || !got[0] {
		t.Errorf("unreadable state: %v", got)
	}
}

// running runs c in the bubble of a synctest, until the end of the test.
func running(t *testing.T, c *Checker) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func TestRunDaily(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := published()
		running(t, checker(t, g, "1.3.0"))
		for _, s := range []struct {
			after time.Duration
			want  int32
		}{{59 * time.Second, 0}, {2 * time.Second, 1}, {23 * time.Hour, 1}, {2 * time.Hour, 2}} {
			time.Sleep(s.after)
			synctest.Wait()
			if got := g.requests.Load(); got != s.want {
				t.Errorf("after %s more: %d requests, want %d", s.after, got, s.want)
			}
		}
	})
}

// A check that failed is made again within the hour.
func TestRunAfterFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := published()
		var down atomic.Bool
		down.Store(true)
		c := checker(t, roundTripper(func(r *http.Request) (*http.Response, error) {
			if down.Load() {
				return nil, http.ErrHandlerTimeout
			}

			return g.RoundTrip(r)
		}), "1.2.0")
		running(t, c)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if got := c.Latest(); got != "" {
			t.Errorf("offline: %q", got)
		}
		down.Store(false)
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := c.Latest(); got != "1.3.0" {
			t.Errorf("online again: %q", got)
		}
	})
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The wall clock decides: the time asleep counts.
func TestStepAfterSleep(t *testing.T) {
	g := published()
	c := checker(t, g, "1.3.0")
	now := time.Now()
	c.now = func() time.Time { return now }
	for _, s := range []struct {
		at   time.Duration
		want int32
	}{{0, 1}, {time.Hour, 1}, {30 * time.Hour, 2}, {-48 * time.Hour, 3}} {
		now = time.Now().Add(s.at)
		c.step(t.Context())
		if got := g.requests.Load(); got != s.want {
			t.Errorf("at %s: %d requests, want %d", s.at, got, s.want)
		}
	}
}

func TestRunDisabled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := published()
		c := checker(t, g, "1.2.0")
		var enabled atomic.Bool
		c.opts.Enabled = enabled.Load
		running(t, c)
		time.Sleep(50 * time.Hour)
		synctest.Wait()
		if n := g.requests.Load(); n != 0 {
			t.Errorf("disabled: %d requests", n)
		}
		enabled.Store(true)
		c.Wake()
		synctest.Wait()
		if got := c.Latest(); got != "1.3.0" {
			t.Errorf("enabled: %q", got)
		}
		enabled.Store(false)
		c.Wake()
		synctest.Wait()
		if got := c.Latest(); got != "" {
			t.Errorf("disabled again: %q", got)
		}
	})
}

func TestRunDevelopmentBuild(t *testing.T) {
	g := published()
	checker(t, g, "dev").Run(t.Context()) // returns
	if n := g.requests.Load(); n != 0 {
		t.Errorf("%d requests", n)
	}
}
