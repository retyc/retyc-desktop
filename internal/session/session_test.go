package session

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
	"golang.org/x/oauth2"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/config"
	"github.com/retyc/retyc-cli/core/crypto"
	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/vault"
)

const (
	passphrase   = "correct horse"
	refreshToken = "refresh-SECRET-token"
)

// fakeIDP is the identity provider and the API: the public login
// configuration, the OIDC discovery, the device login, the token endpoint,
// end_session, GET /user/me and GET /user/me/key/active.
type fakeIDP struct {
	t   *testing.T
	srv *httptest.Server

	mu             sync.Mutex
	requests       int
	scope          string
	pending        int    // polls answered authorization_pending before the token
	pollError      string // OAuth error answered to the polls instead
	refreshError   string // OAuth error answered to the refreshes
	refreshStatus  int    // a status without OAuth error answered to them (a proxy)
	verifyURL      string // replaces the verification URLs when set
	accessTokens   map[string]bool
	issued         int
	revoked        []string
	key            *api.UserKey
	keyStatus      int // status of /user/me/key/active when not zero
	identitySecret string
}

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	f := &fakeIDP{t: t, accessTokens: map[string]bool{}}
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	f.identitySecret = id.String()
	f.key = &api.UserKey{ID: "key-1", PublicKey: id.Recipient().String()}
	f.setPassphrase(passphrase)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login/config/public", f.publicConfig)
	mux.HandleFunc("GET /realm/.well-known/openid-configuration", f.discovery)
	mux.HandleFunc("POST /realm/device", f.device)
	mux.HandleFunc("POST /realm/token", f.token)
	mux.HandleFunc("POST /realm/logout", f.logout)
	mux.HandleFunc("GET /user/me/key/active", f.activeKey)
	mux.HandleFunc("GET /user/me", f.me)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(f.srv.Close)

	return f
}

// setPassphrase encrypts the identity under p, as the web application does
// (a scrypt recipient; a low work factor keeps the tests fast).
func (f *fakeIDP) setPassphrase(p string) {
	r, err := age.NewScryptRecipient(p)
	if err != nil {
		f.t.Fatal(err)
	}
	r.SetWorkFactor(10)
	enc, err := crypto.Encrypt([]byte(f.identitySecret), r)
	if err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	k := *f.key
	k.PrivateKeyEnc = enc
	f.key = &k
}

func (f *fakeIDP) with(fn func(f *fakeIDP)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeIDP) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.requests
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeIDP) publicConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer": f.srv.URL + "/realm", "client_id": "retyc-cli", "scopes": []string{"openid"},
		"web_url": "https://app.test/",
	})
}

func (f *fakeIDP) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                        f.srv.URL + "/realm",
		"device_authorization_endpoint": f.srv.URL + "/realm/device",
		"token_endpoint":                f.srv.URL + "/realm/token",
		"end_session_endpoint":          f.srv.URL + "/realm/logout",
	})
}

func (f *fakeIDP) device(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	verify := ""
	f.with(func(f *fakeIDP) { f.scope, verify = r.PostForm.Get("scope"), f.verifyURL })
	if verify == "" {
		verify = f.srv.URL + "/realm/verify"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"device_code": "dev-code", "user_code": "WXYZ-1234",
		"verification_uri":          verify,
		"verification_uri_complete": verify + "?user_code=WXYZ-1234",
		"expires_in":                600, "interval": 1,
	})
}

// issue returns a new token pair.
func (f *fakeIDP) issue() map[string]any {
	f.issued++
	access := fmt.Sprintf("access-%d", f.issued)
	f.accessTokens[access] = true

	return map[string]any{
		"access_token": access, "token_type": "Bearer", "expires_in": 300, "refresh_token": refreshToken,
	}
}

func (f *fakeIDP) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.PostForm.Get("grant_type") {
	case "urn:ietf:params:oauth:grant-type:device_code":
		if f.pollError != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": f.pollError})

			return
		}
		if f.pending > 0 {
			f.pending--
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "authorization_pending"})

			return
		}
		writeJSON(w, http.StatusOK, f.issue())
	case "refresh_token":
		if f.refreshStatus != 0 {
			w.WriteHeader(f.refreshStatus)
			_, _ = w.Write([]byte("<html>proxy</html>"))

			return
		}
		if f.refreshError != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": f.refreshError})

			return
		}
		writeJSON(w, http.StatusOK, f.issue())
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
	}
}

func (f *fakeIDP) logout(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.with(func(f *fakeIDP) { f.revoked = append(f.revoked, r.PostForm.Get("refresh_token")) })
	w.WriteHeader(http.StatusNoContent)
}

// me answers GET /user/me with the account's e-mail.
func (f *fakeIDP) me(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.accessTokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "unauthorized"})

		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": map[string]any{"id": "u-1", "email": "alice@example.test"}})
}

func (f *fakeIDP) activeKey(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.accessTokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "unauthorized"})

		return
	}
	if f.keyStatus != 0 {
		writeJSON(w, f.keyStatus, map[string]any{"detail": "refused"})

		return
	}
	if r.Header.Get("User-Agent") != "retyc-desktop/test" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": "user agent"})

		return
	}
	if f.key == nil {
		writeJSON(w, http.StatusOK, nil)

		return
	}
	writeJSON(w, http.StatusOK, f.key)
}

// gcmSealer is a Sealer for the tests (AES-GCM, the purpose as additional
// data), as in package vault.
type gcmSealer struct{ aead cipher.AEAD }

func newSealer(t *testing.T) *gcmSealer {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	block, _ := aes.NewCipher(key)
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}

	return &gcmSealer{aead: aead}
}

// brokenSealer is a gcmSealer that stops sealing once broken; it still opens.
type brokenSealer struct {
	*gcmSealer

	broken bool
}

func (s *brokenSealer) Seal(purpose string, plain []byte) ([]byte, error) {
	if s.broken {
		return nil, errors.New("sealing is broken")
	}

	return s.gcmSealer.Seal(purpose, plain)
}

func (s *gcmSealer) Name() string { return "test" }

func (s *gcmSealer) Seal(purpose string, plain []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)

	return s.aead.Seal(nonce, nonce, plain, []byte(purpose)), nil
}

func (s *gcmSealer) Open(purpose string, sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("short")
	}

	return s.aead.Open(nil, sealed[:n], sealed[n:], []byte(purpose))
}

// fakeMounter mounts nothing.
type fakeMounter struct {
	mu      sync.Mutex
	mounted bool
	busy    bool
	// stuck makes Unmount time out with WinFsp not stopping.
	stuck bool
	opts  MountOptions
	point string // the point asked by the last Mount
}

func (m *fakeMounter) Mount(_ context.Context, point string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mounted, m.point = true, point
	if point == "" {
		point = string(m.opts.FirstDrive) + ":"
	}

	return point, nil
}

func (m *fakeMounter) Unmount(_ context.Context, force bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.mounted {
		return mount.ErrNotMounted
	}
	if m.busy && !force {
		return mount.ErrBusy
	}
	if m.stuck {
		return errors.New("unmount: WinFsp did not stop")
	}
	m.mounted = false

	return nil
}

func (m *fakeMounter) State() (mount.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.mounted && m.stuck:
		return mount.Unmounting, nil
	case m.mounted:
		return mount.Mounted, nil
	}

	return mount.Unmounted, nil
}

// memDrives is a DriveMemory in memory.
type memDrives struct {
	mu   sync.Mutex
	last string
	dirs []string
}

func (d *memDrives) UseSpoolDir(dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dirs = append(d.dirs, dir)
}

func (d *memDrives) LastDrive() string {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.last
}

func (d *memDrives) SetLastDrive(drive string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.last = drive
}

// env is a Backend over a fake identity provider and a vault.
type env struct {
	idp     *fakeIDP
	vault   *vault.Vault
	backend *Backend
	mounter *fakeMounter
	drives  *memDrives
	cfg     settings.Config
	cfgMu   sync.Mutex
	log     *strings.Builder
	logMu   *sync.Mutex
}

func (e *env) settings() settings.Config {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()

	return e.cfg
}

func newEnv(t *testing.T, idp *fakeIDP, v *vault.Vault) *env {
	t.Helper()
	if v == nil {
		v = vault.New(filepath.Join(t.TempDir(), "vault"), newSealer(t))
	}
	e := &env{
		idp: idp, vault: v, mounter: &fakeMounter{}, drives: &memDrives{}, cfg: settings.Defaults(),
		log: &strings.Builder{}, logMu: &sync.Mutex{},
	}
	e.backend = New(Config{
		APIURL: idp.srv.URL, UserAgent: "retyc-desktop/test", Vault: v,
		HTTPClient:   &http.Client{Timeout: 5 * time.Second},
		PollInterval: time.Millisecond,
		Settings:     e.settings,
		Drives:       e.drives,
		NewMounter: func(_ *vfs.FS, opts MountOptions) mount.Mounter {
			e.mounter.mu.Lock()
			e.mounter.opts = opts
			e.mounter.mu.Unlock()

			return e.mounter
		},
		Logf: func(format string, args ...any) {
			e.logMu.Lock()
			defer e.logMu.Unlock()
			fmt.Fprintf(e.log, format+"\n", args...)
		},
	})

	return e
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	return c
}

// login runs a device login to its end.
func (e *env) login(t *testing.T) *Session {
	t.Helper()
	l, err := e.backend.StartLogin(ctx(t))
	if err != nil {
		t.Fatalf("StartLogin: %v", err)
	}
	s, err := l.Wait(ctx(t))
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}

	return s.(*Session)
}

func TestLoginUnlockMount(t *testing.T) {
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.pending = 2 })
	e := newEnv(t, idp, nil)
	known := make(chan string, 1)
	e.backend.SetOnAccount(func(email string) { known <- email })

	l, err := e.backend.StartLogin(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	p := l.Prompt()
	if p.UserCode != "WXYZ-1234" || !strings.HasSuffix(p.URL, "/realm/verify?user_code=WXYZ-1234") {
		t.Fatalf("prompt = %+v", p)
	}
	idp.with(func(f *fakeIDP) {
		if f.scope != "openid offline_access" {
			t.Fatalf("scope = %q, want offline_access added", f.scope)
		}
	})
	as, err := l.Wait(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	s := as.(*Session)
	if tok, err := e.vault.LoadToken(); err != nil || tok.RefreshToken != refreshToken {
		t.Fatalf("stored token = %+v, %v", tok, err)
	}

	if err := s.Unlock(ctx(t), nil); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("Unlock without passphrase = %v", err)
	}
	if err := s.Unlock(ctx(t), []byte("wrong")); !errors.Is(err, agent.ErrWrongPassphrase) {
		t.Fatalf("Unlock(wrong) = %v", err)
	}
	if _, err := e.vault.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a wrong passphrase stored an identity: %v", err)
	}
	if s.Account() != "" {
		t.Fatalf("account known before the unlock: %q", s.Account())
	}
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatalf("Unlock(right) = %v", err)
	}
	// The e-mail is fetched in the background, then handed to the agent.
	select {
	case got := <-known:
		if got != "alice@example.test" {
			t.Fatalf("SetOnAccount got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the account e-mail was never handed over")
	}
	if got := s.Account(); got != "alice@example.test" {
		t.Fatalf("Account = %q", got)
	}
	id, err := e.vault.LoadIdentity()
	if err != nil || id.Secret != idp.identitySecret || id.KeyID != "key-1" ||
		id.PublicKey != idp.key.PublicKey || id.PrivateKeyEncSHA256 != Fingerprint(idp.key) {
		t.Fatalf("stored identity = %+v, %v", id, err)
	}

	point, err := s.Mount(ctx(t))
	if err != nil || point != "R:" {
		t.Fatalf("Mount = %q, %v", point, err)
	}
	if err := s.CheckKey(ctx(t)); err != nil {
		t.Fatalf("CheckKey = %v", err)
	}
	if err := s.Unmount(ctx(t), false); err != nil {
		t.Fatalf("Unmount = %v", err)
	}
	if _, err := s.Mount(ctx(t)); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("Mount after Unmount = %v; the identity must be dropped", err)
	}
}

func TestResumeSilent(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}

	// The next start: same vault, a new process.
	e2 := newEnv(t, idp, e.vault)
	as, err := e2.backend.Resume(ctx(t))
	if err != nil {
		t.Fatalf("Resume = %v", err)
	}
	if err := as.Unlock(ctx(t), nil); err != nil {
		t.Fatalf("silent Unlock = %v", err)
	}
	if _, err := as.Mount(ctx(t)); err != nil {
		t.Fatal(err)
	}
}

func TestPassphraseChangedWipesIdentity(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); err != nil {
		t.Fatal(err)
	}

	idp.setPassphrase("new passphrase")
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrKeyChanged) {
		t.Fatalf("CheckKey after a passphrase change = %v", err)
	}

	// A start after the change: the stale identity is wiped, the
	// passphrase asked.
	e2 := newEnv(t, idp, e.vault)
	as, err := e2.backend.Resume(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := as.Unlock(ctx(t), nil); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("Unlock = %v", err)
	}
	if _, err := e.vault.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stale identity is still stored: %v", err)
	}
	if err := as.Unlock(ctx(t), []byte("new passphrase")); err != nil {
		t.Fatal(err)
	}
}

func TestKeyReplacedOrRemoved(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	idp.with(func(f *fakeIDP) {
		k := *f.key
		k.PublicKey = "age1pq1other"
		f.key = &k
	})
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrKeyChanged) {
		t.Fatalf("CheckKey after a rotation = %v", err)
	}
	idp.with(func(f *fakeIDP) { f.key = nil })
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrNoActiveKey) {
		t.Fatalf("CheckKey without key = %v", err)
	}
	if err := s.Unlock(ctx(t), nil); !errors.Is(err, agent.ErrNoActiveKey) {
		t.Fatalf("Unlock without key = %v", err)
	}
	if got := e.backend.WebURL(ctx(t)); got != "https://app.test/" {
		t.Fatalf("WebURL = %q", got)
	}
}

func TestResumeWithoutTokenMakesNoRequest(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	if _, err := e.backend.Resume(ctx(t)); !errors.Is(err, agent.ErrNotLoggedIn) {
		t.Fatalf("Resume = %v", err)
	}
	if n := idp.count(); n != 0 {
		t.Fatalf("%d requests without a stored login", n)
	}
}

func TestResumeVaultFailure(t *testing.T) {
	idp := newFakeIDP(t)
	dir := filepath.Join(t.TempDir(), "vault")
	if err := vault.New(dir, newSealer(t)).SaveToken(&oauth2.Token{RefreshToken: refreshToken}); err != nil {
		t.Fatal(err)
	}
	// Another key: the vault cannot be opened.
	e := newEnv(t, idp, vault.New(dir, newSealer(t)))
	_, err := e.backend.Resume(ctx(t))
	if !errors.Is(err, agent.ErrVault) || errors.Is(err, agent.ErrNotLoggedIn) {
		t.Fatalf("Resume = %v, want ErrVault only", err)
	}
	if strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("the error quotes the token: %v", err)
	}
}

func TestResumeRefreshRefused(t *testing.T) {
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.refreshError = "invalid_grant" })
	e := newEnv(t, idp, nil)
	expired := &oauth2.Token{AccessToken: "old", RefreshToken: refreshToken, Expiry: time.Now().Add(-time.Hour)}
	if err := e.vault.SaveToken(expired); err != nil {
		t.Fatal(err)
	}
	if _, err := e.backend.Resume(ctx(t)); !errors.Is(err, agent.ErrSessionEnded) {
		t.Fatalf("Resume = %v", err)
	}
}

func TestResumeRefreshTransient(t *testing.T) {
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.refreshError = "temporarily_unavailable" })
	e := newEnv(t, idp, nil)
	expired := &oauth2.Token{AccessToken: "old", RefreshToken: refreshToken, Expiry: time.Now().Add(-time.Hour)}
	if err := e.vault.SaveToken(expired); err != nil {
		t.Fatal(err)
	}
	_, err := e.backend.Resume(ctx(t))
	if !errors.Is(err, agent.ErrOffline) || errors.Is(err, agent.ErrSessionEnded) {
		t.Fatalf("Resume = %v", err)
	}
}

func TestResumeOffline(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	if err := e.vault.SaveToken(&oauth2.Token{AccessToken: "a", RefreshToken: refreshToken}); err != nil {
		t.Fatal(err)
	}
	idp.srv.Close()
	if _, err := e.backend.Resume(ctx(t)); !errors.Is(err, agent.ErrOffline) {
		t.Fatalf("Resume = %v", err)
	}
}

func TestConfigRefusals(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusBadGateway:      agent.ErrOffline,
		http.StatusUpgradeRequired: agent.ErrUpgradeRequired,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		e := newEnv(t, &fakeIDP{srv: srv}, nil)
		if _, err := e.backend.StartLogin(ctx(t)); !errors.Is(err, want) {
			t.Errorf("status %d: StartLogin = %v, want %v", status, err, want)
		}
		srv.Close()
	}
}

func TestSessionRevokedOnServer(t *testing.T) {
	// The API refuses the access token (revoked before its expiry): one
	// refresh is forced; refused for good, the session has ended.
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	idp.with(func(f *fakeIDP) {
		f.accessTokens = map[string]bool{}
		f.refreshError = "invalid_grant"
	})
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrSessionEnded) {
		t.Fatalf("CheckKey = %v", err)
	}
}

func TestAccessTokenRefreshedOn401(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	idp.with(func(f *fakeIDP) { f.accessTokens = map[string]bool{} })
	if err := s.CheckKey(ctx(t)); err != nil {
		t.Fatalf("CheckKey = %v; a 401 must refresh the access token once", err)
	}
}

func TestUpgradeRequired(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	idp.with(func(f *fakeIDP) { f.keyStatus = http.StatusUpgradeRequired })
	if err := s.Unlock(ctx(t), nil); !errors.Is(err, agent.ErrUpgradeRequired) {
		t.Fatalf("Unlock = %v", err)
	}
	idp.with(func(f *fakeIDP) { f.keyStatus = http.StatusBadGateway })
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrOffline) {
		t.Fatalf("CheckKey = %v", err)
	}
}

func TestLoginRefusedOrExpired(t *testing.T) {
	for oauthErr, want := range map[string]error{
		"access_denied": agent.ErrLoginDenied,
		"expired_token": agent.ErrLoginExpired,
	} {
		t.Run(oauthErr, func(t *testing.T) {
			idp := newFakeIDP(t)
			idp.with(func(f *fakeIDP) { f.pollError = oauthErr })
			e := newEnv(t, idp, nil)
			l, err := e.backend.StartLogin(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := l.Wait(ctx(t)); !errors.Is(err, want) {
				t.Fatalf("Wait = %v, want %v", err, want)
			}
			if _, err := e.vault.LoadToken(); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a refused login stored a token: %v", err)
			}
		})
	}
}

func TestLoginCancelled(t *testing.T) {
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.pending = 1 << 30 })
	e := newEnv(t, idp, nil)
	l, err := e.backend.StartLogin(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if _, err := l.Wait(c); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait = %v", err)
	}
}

func TestRevoke(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Revoke(ctx(t)); err != nil {
		t.Fatal(err)
	}
	idp.with(func(f *fakeIDP) {
		if len(f.revoked) != 1 || f.revoked[0] != refreshToken {
			t.Fatalf("revoked = %v", f.revoked)
		}
	})
}

// TestAgentEndToEnd drives the agent over this backend, from the first
// start to the logout, and checks that its log carries no secret
// (acceptance criterion 6 of spec § 8.6, for what the agent logs itself).
func TestAgentEndToEnd(t *testing.T) {
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.pending = 1 })
	e := newEnv(t, idp, nil)
	a := agent.New(e.backend, agent.Options{
		Logf: func(format string, args ...any) {
			e.logMu.Lock()
			defer e.logMu.Unlock()
			fmt.Fprintf(e.log, format+"\n", args...)
		},
	})
	defer func() { _ = a.Close(context.Background()) }()
	a.Start()
	if st := a.Status(); st.State != agent.Disconnected {
		t.Fatalf("first start: %+v", st)
	}
	if _, err := a.Login(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for a.Status().State != agent.Locked && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if err := a.Unlock([]byte("bad-horse-42")); !errors.Is(err, agent.ErrWrongPassphrase) {
		t.Fatalf("Unlock(wrong) = %v", err)
	}
	if err := a.Unlock([]byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	if st := a.Status(); st.State != agent.Mounted || st.Drive != "R:" {
		t.Fatalf("after unlock: %+v", st)
	}

	e.mounter.mu.Lock()
	e.mounter.busy = true
	e.mounter.mu.Unlock()
	if err := a.Logout(false); !errors.Is(err, agent.ErrBusy) {
		t.Fatalf("Logout with files open = %v", err)
	}
	if err := a.Logout(true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.vault.LoadToken(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("token left after logout: %v", err)
	}
	if _, err := e.vault.LoadIdentity(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("identity left after logout: %v", err)
	}
	idp.with(func(f *fakeIDP) {
		if len(f.revoked) != 1 {
			t.Fatalf("revoked = %v", f.revoked)
		}
	})

	e.logMu.Lock()
	defer e.logMu.Unlock()
	for _, secret := range []string{passphrase, "bad-horse-42", refreshToken, "access-", idp.identitySecret} {
		if strings.Contains(e.log.String(), secret) {
			t.Fatalf("the log carries %q:\n%s", secret, e.log.String())
		}
	}
}

func TestRefreshRefusedByAProxyIsOffline(t *testing.T) {
	// A 4xx without an OAuth error comes from whatever stands in between:
	// nothing is wiped.
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.refreshStatus = http.StatusForbidden })
	e := newEnv(t, idp, nil)
	expired := &oauth2.Token{AccessToken: "old", RefreshToken: refreshToken, Expiry: time.Now().Add(-time.Hour)}
	if err := e.vault.SaveToken(expired); err != nil {
		t.Fatal(err)
	}
	_, err := e.backend.Resume(ctx(t))
	if !errors.Is(err, agent.ErrOffline) || errors.Is(err, agent.ErrSessionEnded) {
		t.Fatalf("Resume = %v, want ErrOffline", err)
	}
}

func TestRefreshedTokenNotStoredIsVault(t *testing.T) {
	// The refresh works but the vault cannot store its token: a vault
	// problem, not "logged out".
	idp := newFakeIDP(t)
	sealer := &brokenSealer{gcmSealer: newSealer(t)}
	e := newEnv(t, idp, vault.New(filepath.Join(t.TempDir(), "vault"), sealer))
	expired := &oauth2.Token{AccessToken: "old", RefreshToken: refreshToken, Expiry: time.Now().Add(-time.Hour)}
	if err := e.vault.SaveToken(expired); err != nil {
		t.Fatal(err)
	}
	sealer.broken = true
	if _, err := e.backend.Resume(ctx(t)); !errors.Is(err, agent.ErrVault) || errors.Is(err, agent.ErrSessionEnded) {
		t.Fatalf("Resume = %v, want ErrVault", err)
	}
}

func TestPersistent401EndsTheSession(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	// Every access token is refused, the refresh works.
	idp.with(func(f *fakeIDP) { f.keyStatus = http.StatusUnauthorized })
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrSessionEnded) {
		t.Fatalf("CheckKey = %v", err)
	}
	idp.with(func(f *fakeIDP) { f.keyStatus = http.StatusForbidden })
	if err := s.CheckKey(ctx(t)); !errors.Is(err, agent.ErrForbidden) {
		t.Fatalf("CheckKey = %v", err)
	}
}

func TestVerificationURLMustBeHTTPS(t *testing.T) {
	idp := newFakeIDP(t)
	idp.with(func(f *fakeIDP) { f.verifyURL = "http://idp.example.test/verify" })
	e := newEnv(t, idp, nil)
	if _, err := e.backend.StartLogin(ctx(t)); err == nil {
		t.Fatal("an http verification page was accepted")
	}
	idp.with(func(f *fakeIDP) { f.verifyURL = "javascript:alert(1)" })
	if _, err := e.backend.StartLogin(ctx(t)); err == nil {
		t.Fatal("a javascript: verification page was accepted")
	}
}

func TestAbandonedApprovalIsRevokedNotStored(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	l, err := e.backend.StartLogin(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	dl := l.(*deviceLogin)
	tok := &oauth2.Token{AccessToken: "a", RefreshToken: refreshToken}
	dl.revoke(tok)
	idp.with(func(f *fakeIDP) {
		if len(f.revoked) != 1 {
			t.Fatalf("revoked = %v", f.revoked)
		}
	})
	if _, err := e.vault.LoadToken(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a token was stored: %v", err)
	}
}

func TestRevokeStored(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	if err := e.backend.RevokeStored(ctx(t)); err != nil {
		t.Fatalf("RevokeStored without token = %v", err)
	}
	e.login(t)
	if err := e.backend.RevokeStored(ctx(t)); err != nil {
		t.Fatal(err)
	}
	idp.with(func(f *fakeIDP) {
		if len(f.revoked) != 1 || f.revoked[0] != refreshToken {
			t.Fatalf("revoked = %v", f.revoked)
		}
	})
}

func TestMountFollowsTheSettings(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	// Automatic: from R:, then the letter remembered.
	if p, err := s.Mount(ctx(t)); err != nil || p != "R:" || e.drives.LastDrive() != "R:" {
		t.Fatalf("Mount = %q, %v; remembered %q", p, err, e.drives.LastDrive())
	}
	if err := s.Unmount(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	e.drives.SetLastDrive("S:")
	e.cfgMu.Lock()
	e.cfg.Mount.ReadOnly = true
	e.cfg.Mount.LocalFiles = []string{"~$*"}
	e.cfgMu.Unlock()
	if err := s.Unlock(ctx(t), nil); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Mount(ctx(t)); err != nil || p != "S:" {
		t.Fatalf("Mount = %q, %v; want the remembered S:", p, err)
	}
	e.mounter.mu.Lock()
	opts := e.mounter.opts
	e.mounter.mu.Unlock()
	if !opts.ReadOnly || len(opts.LocalFiles) != 1 {
		t.Fatalf("mount options = %+v", opts)
	}
	if err := s.Unmount(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	// A fixed letter is asked as is.
	e.cfgMu.Lock()
	e.cfg.Desktop.Drive = "T:"
	e.cfgMu.Unlock()
	if err := s.Unlock(ctx(t), nil); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Mount(ctx(t)); err != nil || p != "T:" || e.mounter.point != "T:" {
		t.Fatalf("Mount = %q, %v", p, err)
	}
	if e.drives.LastDrive() != "S:" {
		t.Fatal("a fixed letter was remembered as the automatic one")
	}
}

func TestUnmountThatDoesNotStopKeepsTheDrive(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); err != nil {
		t.Fatal(err)
	}
	e.mounter.mu.Lock()
	e.mounter.stuck = true
	e.mounter.mu.Unlock()
	short, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := s.Unmount(short, true); !errors.Is(err, agent.ErrUnmountFailed) {
		t.Fatalf("Unmount = %v", err)
	}
	if _, err := s.Mount(ctx(t)); !errors.Is(err, mount.ErrAlreadyMounted) {
		t.Fatalf("Mount while the drive may still be there = %v", err)
	}
	e.mounter.mu.Lock()
	e.mounter.stuck = false
	e.mounter.mu.Unlock()
	if err := s.Unmount(ctx(t), true); err != nil {
		t.Fatalf("Unmount again = %v", err)
	}
	if s.Mounted() {
		t.Fatal("Mounted after Unmount")
	}
}

func TestMountReportsAuthErrors(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	var asked int
	e.backend.SetOnSuspect(func() { asked++ })
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); err != nil {
		t.Fatal(err)
	}
	e.mounter.mu.Lock()
	hook := e.mounter.opts.OnAuthError
	e.mounter.mu.Unlock()
	if hook == nil {
		t.Fatal("the mount has no hook for authentication errors")
	}
	hook()
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
}

func TestMountChecksTheSpoolDir(t *testing.T) {
	idp := newFakeIDP(t)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	missing := filepath.Join(t.TempDir(), "spool")
	e.backend.cfg.DefaultSpoolDir = missing
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); err != nil {
		t.Fatalf("Mount = %v", err)
	}
	if fi, err := os.Stat(missing); err != nil || !fi.IsDir() {
		t.Fatalf("the spool directory was not created: %v", err)
	}
	chosen := t.TempDir()
	e.cfgMu.Lock()
	e.cfg.Mount.SpoolDir = chosen
	e.cfgMu.Unlock()
	if err := s.Unmount(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Unlock(ctx(t), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); err != nil {
		t.Fatalf("Mount = %v", err)
	}
	// Remembered, for what may wait there once the setting changes.
	if got := e.drives.dirs; len(got) != 1 || got[0] != settings.PrivateSpoolDir(chosen) {
		t.Fatalf("spool directories remembered: %v", got)
	}
	if err := s.Unmount(ctx(t), false); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.cfgMu.Lock()
	e.cfg.Mount.SpoolDir = file
	e.cfgMu.Unlock()
	if err := s.Unlock(ctx(t), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mount(ctx(t)); !errors.Is(err, agent.ErrSpool) {
		t.Fatalf("Mount over a file = %v", err)
	}
}

// TestTransferClientTakesTheSettingsInForce changes the retries after the
// login: the client of the next transfer applies them.
func TestTransferClientTakesTheSettingsInForce(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer api.Close()
	e := newEnv(t, newFakeIDP(t), nil)
	s := e.login(t)
	s.apiURL = api.URL
	for _, attempts := range []int{1, 2} {
		e.cfgMu.Lock()
		e.cfg.API.Retry = settings.Retry{MaxWait: settings.Duration(10 * time.Second), MaxAttempts: attempts}
		e.cfgMu.Unlock()
		mu.Lock()
		calls = 0
		mu.Unlock()
		if err := s.TransferClient().Get(ctx(t), "/user/capabilities/upload", nil); err == nil {
			t.Fatal("no error from a busy server")
		}
		mu.Lock()
		if calls != attempts {
			t.Errorf("%d requests with %d attempts", calls, attempts)
		}
		mu.Unlock()
	}
}

func TestPlainHTTPEndpointRefused(t *testing.T) {
	for name, endpoint := range map[string]string{
		"remote":   "http://idp.test/token",
		"loopback": "http://127.0.0.2/token", // not one of the development exceptions
		"no host":  "https:///token",
	} {
		t.Run(name, func(t *testing.T) {
			ok := "https://idp.test/x"
			for _, c := range []config.OIDCConfig{
				{DeviceAuthURL: endpoint, TokenURL: ok, EndSessionURL: ok},
				{DeviceAuthURL: ok, TokenURL: endpoint, EndSessionURL: ok},
				{DeviceAuthURL: ok, TokenURL: ok, EndSessionURL: endpoint},
			} {
				if checkEndpoints(&c) == nil {
					t.Errorf("accepted: %+v", c)
				}
			}
		})
	}
	// The development server, and an identity provider without end_session.
	local := "http://localhost:8080/x"
	if err := checkEndpoints(&config.OIDCConfig{DeviceAuthURL: local, TokenURL: local}); err != nil {
		t.Fatal(err)
	}
}

// The API announces an issuer whose document points over plain http: no login
// starts.
func TestDiscoveryWithPlainHTTPEndpoint(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/config/public" {
			writeJSON(w, http.StatusOK, map[string]any{"issuer": srv.URL, "client_id": "c"})

			return
		}
		writeJSON(w, http.StatusOK, map[string]any{ //nolint:gosec // G101: URLs, not credentials
			"issuer": srv.URL, "device_authorization_endpoint": srv.URL + "/device",
			"token_endpoint": "http://idp.test/token",
		})
	}))
	t.Cleanup(srv.Close)
	b := &Backend{apiURL: srv.URL, http: NewHTTPClient("test")}
	if _, err := b.oidcConfig(ctx(t)); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("oidcConfig = %v", err)
	}
}

func TestIdentityClientSendsNothingInTheClear(t *testing.T) {
	post := func(c *http.Client, url string) error {
		req, err := http.NewRequestWithContext(ctx(t), http.MethodPost, url, strings.NewReader("refresh_token=x"))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}

		return err
	}
	if err := post(NewHTTPClient("test"), "http://idp.test/token"); !errors.Is(err, api.ErrPlainHTTP) {
		t.Fatalf("plain http = %v", err)
	}

	reached := false
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(plain.Close)
	for _, target := range []string{"http://idp.test/token", plain.URL} {
		tlsSrv := httptest.NewTLSServer(http.RedirectHandler(target, http.StatusTemporaryRedirect))
		c := NewHTTPClient("test")
		c.Transport = tlsSrv.Client().Transport // trusts the test certificate
		if err := post(c, tlsSrv.URL); !errors.Is(err, api.ErrPlainHTTP) {
			t.Errorf("redirect to %s = %v", target, err)
		}
		tlsSrv.Close()
	}
	if reached {
		t.Fatal("the request followed the redirect")
	}
}

func TestRevokeStoredUnreadable(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t, newFakeIDP(t), vault.New(dir, newSealer(t)))
	e.login(t)
	if err := os.WriteFile(filepath.Join(dir, "token.sealed"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.backend.RevokeStored(ctx(t)); err == nil {
		t.Fatal("an unreadable login was taken for none")
	}
}

// A chosen spool_dir may be shared: the mount is given the directory of the
// agent in it.
func TestSettingsOfTheSessionUseAPrivateSpoolDir(t *testing.T) {
	e := newEnv(t, newFakeIDP(t), nil)
	if got := e.backend.cfg.Settings().Mount.SpoolDir; got != "" {
		t.Fatalf("default spool_dir = %q", got)
	}
	chosen := t.TempDir()
	e.cfgMu.Lock()
	e.cfg.Mount.SpoolDir = chosen
	e.cfgMu.Unlock()
	if got := e.backend.cfg.Settings().Mount.SpoolDir; got != settings.PrivateSpoolDir(chosen) {
		t.Fatalf("spool_dir = %q", got)
	}
}
