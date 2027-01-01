// Package update looks for a newer stable release of the agent on GitHub, once
// a day, and tells of it. It downloads and installs nothing (spec § 8.5).
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/retyc/retyc-desktop/internal/settings"
)

// baseURL is where the releases are. A variable for the tests, and for a local
// build linked with -X to try the agent against another server.
var baseURL = "https://github.com"

const (
	releasesPath = "/retyc/retyc-desktop/releases"
	// checksumsFile is published with the files of a release.
	checksumsFile = "retyc-desktop_sha256_checksums.txt"
)

const (
	// firstDelay leaves the start of the agent alone.
	firstDelay = time.Minute
	// checkEvery is the time between two checks that succeed.
	checkEvery = 24 * time.Hour
	// wakeEvery is the time between two looks at the clock, and so between two
	// tries of a check that fails: a timer of a day would stop while the
	// computer sleeps.
	wakeEvery = time.Hour
)

var (
	// errNotReady is a release whose files are not published yet: it is created
	// before the CI builds them.
	errNotReady = errors.New("the files of the release are not published yet")
	errAnswer   = errors.New("unexpected answer")
	errRequest  = errors.New("the server is unreachable")
)

// Options configures New.
type Options struct {
	// Version is the version that runs (buildinfo.Version).
	Version string
	// Client makes the requests. Its redirects are never followed.
	Client *http.Client
	// Enabled reports whether the user wants the checks.
	Enabled func() bool
	// StatePath is the file that remembers the version told of.
	StatePath string
	// Logf receives the messages of the checks.
	Logf func(format string, args ...any)
}

// Checker looks for a newer release. It is safe for concurrent use.
type Checker struct {
	opts   Options
	client *http.Client
	wake   chan struct{}
	now    func() time.Time

	// last is when a check last succeeded, and failing is set since the last one
	// failed: for Run only.
	last    time.Time
	failing bool

	mu     sync.Mutex
	latest string
	listen func(version string, tell bool)
}

// New returns a Checker, which does nothing until Run.
func New(opts Options) *Checker {
	client := *opts.Client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &Checker{opts: opts, client: &client, wake: make(chan struct{}, 1), now: time.Now}
}

// Listen sets what is called when Latest changes. tell is set for a version the
// user was never told of. Call it before Run.
func (c *Checker) Listen(f func(version string, tell bool)) { c.listen = f }

// Latest returns the newer version available, "" when none is known.
func (c *Checker) Latest() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.latest
}

// Page returns the address of the page to download the newer version from, or
// the latest one when none is known. It is never one the server gave.
func (c *Checker) Page() string {
	if v := c.Latest(); v != "" {
		return baseURL + releasesPath + "/tag/v" + v
	}

	return baseURL + releasesPath + "/latest"
}

// Wake makes Run read the setting again, and check if a check is due.
func (c *Checker) Wake() {
	select {
	case c.wake <- struct{}{}:
	default: // already asked
	}
}

// Run checks until ctx ends. It returns at once for a build that is not a
// release.
func (c *Checker) Run(ctx context.Context) {
	if !releasedVersion.MatchString(c.opts.Version) {
		c.opts.Logf("update: not a release, no check")

		return
	}
	timer := time.NewTimer(firstDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.wake:
		case <-timer.C:
		}
		c.step(ctx)
		timer.Reset(wakeEvery)
	}
}

// step checks when it is time to.
func (c *Checker) step(ctx context.Context) {
	if !c.opts.Enabled() {
		c.last = time.Time{} // enabled again, it checks at once
		c.set("")

		return
	}
	// Round strips the monotonic clock, which may stop during sleep.
	now := c.now().Round(0)
	if since := now.Sub(c.last); since >= 0 && since < checkEvery {
		return
	}
	version, err := c.find(ctx)
	switch {
	case ctx.Err() != nil:
		return
	case err != nil:
		if !c.failing {
			c.opts.Logf("update: %v", err)
		}
		c.failing = true

		return
	case !c.opts.Enabled(): // disabled meanwhile: Wake comes
		return
	}
	c.last, c.failing = now, false
	c.set(version)
}

// set changes Latest, and tells of it.
func (c *Checker) set(version string) {
	c.mu.Lock()
	changed := version != c.latest
	c.latest = version
	c.mu.Unlock()
	if !changed {
		return
	}
	tell := false
	if version != "" {
		c.opts.Logf("update: version %s is available", version)
		tell = c.remember(version)
	}
	if c.listen != nil {
		c.listen(version, tell)
	}
}

// find returns the latest stable version when it is newer and its files are
// published, "" when there is none.
func (c *Checker) find(ctx context.Context) (string, error) {
	status, location, err := c.head(ctx, releasesPath+"/latest")
	if err != nil {
		return "", err
	}
	if status < 300 || status > 399 || location == nil {
		return "", fmt.Errorf("%w: status %d, not a redirect", errAnswer, status)
	}
	version, err := versionIn(location)
	if err != nil || !newer(version, c.opts.Version) {
		return "", err
	}

	status, _, err = c.head(ctx, releasesPath+"/download/v"+version+"/"+checksumsFile)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusNotFound:
		return "", errNotReady
	case status >= 400:
		return "", fmt.Errorf("%w: status %d for the files", errAnswer, status)
	}

	return version, nil
}

// versionIn returns the version of the page of a release, "" for the page of
// all the releases, where GitHub leads when none is stable.
func versionIn(location *url.URL) (string, error) {
	if location.Scheme+"://"+location.Host != baseURL {
		return "", fmt.Errorf("%w: another server", errAnswer)
	}
	if location.Path == releasesPath {
		return "", nil
	}
	version, ok := strings.CutPrefix(location.Path, releasesPath+"/tag/v")
	if !ok || !stableVersion.MatchString(version) {
		return "", fmt.Errorf("%w: not a stable release", errAnswer)
	}

	return version, nil
}

// head makes a request, and returns the status of the answer and where it leads,
// nil for nowhere.
func (c *Checker) head(ctx context.Context, path string) (int, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, baseURL+path, nil)
	if err != nil {
		return 0, nil, errRequest
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, nil, errRequest // the cause may name a proxy
	}
	defer func() { _ = resp.Body.Close() }()
	location, err := resp.Location()
	if err != nil {
		location = nil
	}

	return resp.StatusCode, location, nil
}

// state is the content of StatePath.
type state struct {
	Notified string `json:"notified"`
}

// remember writes that the user is told of version, and reports whether that is
// new. It comes before the notification: one lost is better than one repeated,
// for the window offers the version anyway.
func (c *Checker) remember(version string) bool {
	var s state
	if b, err := os.ReadFile(c.opts.StatePath); err == nil {
		_ = json.Unmarshal(b, &s) // unreadable: as if there were none
	}
	if s.Notified == version {
		return false
	}
	b, err := json.Marshal(state{Notified: version})
	if err == nil {
		err = settings.WriteAtomic(c.opts.StatePath, append(b, '\n'))
	}
	if err != nil {
		c.opts.Logf("update: %v", err)
	}

	return true
}
