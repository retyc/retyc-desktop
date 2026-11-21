// Package session is the Backend of the agent over the core of retyc-cli: the
// device login, the stored login (vault), the unlock of the user's key and
// the mount of the datarooms. It maps the errors of the core to the ones of
// package agent.
//
// The core keeps two settings process-wide, which New sets: the token store
// (auth.SetTokenStore, the vault) and the identity cache
// (service.SetIdentityCache, the vault). There is one Backend per process.
// It never calls config.SetEnvLogin: the agent does not log in from the
// environment.
package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"golang.org/x/oauth2"

	"github.com/retyc/retyc-cli/pkg/api"
	"github.com/retyc/retyc-cli/pkg/auth"
	"github.com/retyc/retyc-cli/pkg/config"
	"github.com/retyc/retyc-cli/pkg/service"
	"github.com/retyc/retyc-cli/pkg/vfs"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/mount/fusefs"
	"github.com/retyc/retyc-desktop/internal/vault"
)

// OfflineScope is the scope that makes the login an offline token, which
// does not expire after a week of inactivity like the ordinary refresh token
// (spec § 12).
const OfflineScope = "offline_access"

// Config configures a Backend.
type Config struct {
	// APIURL is the Retyc API.
	APIURL string
	// UserAgent is sent to the API and the identity provider.
	UserAgent string
	// Vault keeps the login token and the identity.
	Vault *vault.Vault
	// Logf receives the messages of the session and of the mount, which
	// carry no name (fusefs.SafeLogf is applied). nil discards them.
	Logf func(format string, args ...any)
	// SpoolDir is the directory of the write spools; empty means the
	// temporary directory.
	SpoolDir string
	// HTTPClient talks to the identity provider and the public login
	// configuration; nil means NewHTTPClient(UserAgent).
	HTTPClient *http.Client
	// NewMounter returns the mounter of a tree; nil means the mount of the
	// platform (WinFsp on Windows).
	NewMounter func(tree *vfs.FS, logf func(format string, args ...any)) mount.Mounter
	// PollInterval replaces the polling interval of the device login when
	// positive (tests).
	PollInterval time.Duration
}

// NewHTTPClient returns the client of the requests made outside the API
// client: the public login configuration and the identity provider. It uses
// the transport of the core (api.BaseTransport: proxy, TLS roots).
func NewHTTPClient(userAgent string) *http.Client {
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: &api.UserAgentTransport{UserAgent: userAgent, Base: api.BaseTransport(false)},
	}
}

// Backend implements agent.Backend.
type Backend struct {
	cfg   Config
	http  *http.Client
	cache *identityCache
	logf  func(format string, args ...any)

	mu     sync.Mutex
	oidc   *config.OIDCConfig
	webURL string
}

var _ agent.Backend = (*Backend)(nil)

// New returns the Backend of cfg and makes its vault the token store and the
// identity cache of the core.
func New(cfg Config) *Backend {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = NewHTTPClient(cfg.UserAgent)
	}
	if cfg.NewMounter == nil {
		cfg.NewMounter = platformMounter
	}
	logf := cfg.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	b := &Backend{cfg: cfg, http: cfg.HTTPClient, cache: &identityCache{v: cfg.Vault}, logf: logf}
	auth.SetTokenStore(vault.TokenStore{V: cfg.Vault})
	service.SetIdentityCache(b.cache)

	return b
}

// oidcConfig returns the OIDC configuration of the API, with OfflineScope
// added. It is fetched once.
func (b *Backend) oidcConfig(ctx context.Context) (config.OIDCConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.oidc != nil {
		return *b.oidc, nil
	}
	cfg, err := api.FetchOIDCConfig(ctx, b.cfg.APIURL, b.http)
	if err != nil {
		return config.OIDCConfig{}, fmt.Errorf("OIDC configuration: %w", classifyConfig(err))
	}
	if !slices.Contains(cfg.Scopes, OfflineScope) {
		cfg.Scopes = append(slices.Clone(cfg.Scopes), OfflineScope)
	}
	b.oidc = cfg

	return *cfg, nil
}

// WebURL implements agent.Backend: the web_url of the public login
// configuration, which the core does not decode.
func (b *Backend) WebURL(ctx context.Context) string {
	b.mu.Lock()
	known := b.webURL
	b.mu.Unlock()
	if known != "" {
		return known
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.cfg.APIURL+"/login/config/public", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	var pub struct {
		WebURL string `json:"web_url"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&pub) != nil {
		return ""
	}
	if u, err := url.Parse(pub.WebURL); err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	b.mu.Lock()
	b.webURL = pub.WebURL
	b.mu.Unlock()

	return pub.WebURL
}

// Resume implements agent.Backend.
func (b *Backend) Resume(ctx context.Context) (agent.Session, error) {
	// No token, no request: a first start works without network.
	if _, err := auth.Tokens().Load(); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, agent.ErrNotLoggedIn
		}

		return nil, fmt.Errorf("%w: %w", agent.ErrVault, err)
	}
	oidc, err := b.oidcConfig(ctx)
	if err != nil {
		return nil, err
	}
	tok, err := auth.GetValidToken(ctx, oidc, b.http)
	if err != nil {
		return nil, fmt.Errorf("stored login: %w", classify(err))
	}

	return b.newSession(oidc, tok), nil
}

// newSession returns the session of tok, refreshed when it expires and
// written back to the vault.
func (b *Backend) newSession(oidc config.OIDCConfig, tok *oauth2.Token) *Session {
	src := auth.NewRefreshingTokenSource(tok, oidc, b.http, true)

	return &Session{
		b: b, oidc: oidc, src: src,
		client: api.New(b.cfg.APIURL, b.cfg.UserAgent, src, false, false),
	}
}

// StartLogin implements agent.Backend: a device login (RFC 8628) asking for
// an offline token.
func (b *Backend) StartLogin(ctx context.Context) (agent.Login, error) {
	oidc, err := b.oidcConfig(ctx)
	if err != nil {
		return nil, err
	}
	dar, err := auth.RequestDeviceCode(ctx, oidc, b.http)
	if err != nil {
		return nil, fmt.Errorf("device login: %w", classify(err))
	}
	if dar.DeviceCode == "" || dar.VerificationURI == "" && dar.VerificationURIComplete == "" {
		return nil, errors.New("device login: incomplete answer of the identity provider")
	}
	target := dar.VerificationURIComplete
	if target == "" {
		target = dar.VerificationURI
	}
	if u, err := url.Parse(target); err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("device login: the verification URL is not a web page")
	}

	return &deviceLogin{b: b, oidc: oidc, dar: dar, url: target}, nil
}

// ForgetIdentity implements agent.Backend.
func (b *Backend) ForgetIdentity() error {
	if err := b.cfg.Vault.DeleteIdentity(); err != nil {
		return fmt.Errorf("%w: %w", agent.ErrVault, err)
	}

	return nil
}

// ForgetAll implements agent.Backend.
func (b *Backend) ForgetAll() error {
	if err := b.cfg.Vault.Wipe(); err != nil {
		return fmt.Errorf("%w: %w", agent.ErrVault, err)
	}

	return nil
}

// deviceLogin implements agent.Login.
type deviceLogin struct {
	b    *Backend
	oidc config.OIDCConfig
	dar  *auth.DeviceAuthResponse
	url  string
}

func (l *deviceLogin) Prompt() agent.LoginPrompt {
	return agent.LoginPrompt{UserCode: l.dar.UserCode, URL: l.url}
}

// maxPollFailures is how many polls in a row may fail on the network before
// the login gives up.
const maxPollFailures = 5

// pollState is the progress of the polling of a device login.
type pollState struct {
	interval time.Duration
	failures int
}

// Wait implements agent.Login: it polls the identity provider until the
// login is approved, refused or expired, then stores the token.
func (l *deviceLogin) Wait(ctx context.Context) (agent.Session, error) {
	st := pollState{interval: time.Duration(l.dar.Interval) * time.Second}
	if st.interval <= 0 {
		st.interval = 5 * time.Second
	}
	if l.b.cfg.PollInterval > 0 {
		st.interval = l.b.cfg.PollInterval
	}
	expires := time.Duration(l.dar.ExpiresIn) * time.Second
	if expires <= 0 {
		expires = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, expires)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, agent.ErrLoginExpired
			}

			return nil, ctx.Err()
		case <-time.After(st.interval):
		}
		tok, err := l.poll(ctx, &st)
		if err != nil {
			return nil, err
		}
		if tok == nil {
			continue
		}
		if err := auth.Tokens().Save(tok); err != nil {
			return nil, fmt.Errorf("%w: storing the login: %w", agent.ErrVault, err)
		}

		return l.b.newSession(l.oidc, tok), nil
	}
}

// poll asks the identity provider once. It returns the token of an approved
// login, nil to poll again, or the error that ends the login. A few network
// failures in a row are tolerated.
func (l *deviceLogin) poll(ctx context.Context, st *pollState) (*oauth2.Token, error) {
	tok, err := auth.PollToken(ctx, l.oidc, l.dar.DeviceCode, l.b.http)
	switch {
	case err == nil:
		st.failures = 0

		return tok, nil // nil while the approval is pending
	case ctx.Err() != nil:
		return nil, nil //nolint:nilerr // the end of ctx is reported by Wait
	case errors.Is(err, auth.ErrSlowDown):
		st.interval += 5 * time.Second

		return nil, nil
	case errors.Is(err, auth.ErrDeviceCodeExpired):
		return nil, agent.ErrLoginExpired
	case errors.Is(err, auth.ErrAccessDenied):
		return nil, agent.ErrLoginDenied
	case errors.Is(classify(err), agent.ErrOffline):
		if st.failures++; st.failures < maxPollFailures {
			return nil, nil
		}

		return nil, fmt.Errorf("device login: %w", classify(err))
	}

	return nil, fmt.Errorf("device login: %w", err)
}

// classify maps an error of the core to the errors of package agent, keeping
// it in the chain. The order matters: a store failure is also ErrNoToken
// (auth.ErrTokenStore is checked first), and a permanent refusal of the
// login reaches the API client wrapped in a *url.Error.
func classify(err error) error {
	var he *api.HTTPError
	var re *auth.RefreshError
	var ne net.Error
	var ue *url.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrTokenStore):
		return fmt.Errorf("%w: %w", agent.ErrVault, err)
	case errors.Is(err, auth.ErrNoToken):
		return fmt.Errorf("%w: %w", agent.ErrNotLoggedIn, err)
	case auth.IsPermanent(err):
		return fmt.Errorf("%w: %w", agent.ErrSessionEnded, err)
	case errors.As(err, &he):
		switch {
		case he.Status == http.StatusUpgradeRequired:
			return fmt.Errorf("%w: %w", agent.ErrUpgradeRequired, err)
		case he.Status >= http.StatusInternalServerError, he.Status == http.StatusTooManyRequests,
			he.Status == http.StatusRequestTimeout:
			return fmt.Errorf("%w: %w", agent.ErrOffline, err)
		}

		return err
	case errors.As(err, &re), errors.As(err, &ne), errors.As(err, &ue),
		errors.Is(err, context.DeadlineExceeded):
		// A refusal that is not permanent (IsPermanent above): the identity
		// provider failing or throttling.
		return fmt.Errorf("%w: %w", agent.ErrOffline, err)
	}

	return err
}

// classifyConfig maps a failure of api.FetchOIDCConfig, whose refusals are
// plain errors quoting the status ("API error 503: …"): 426 is
// ErrUpgradeRequired; anything else but the end of the caller's context
// makes the service unreachable for the agent, which tries again.
func classifyConfig(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case strings.Contains(err.Error(), fmt.Sprintf("API error %d", http.StatusUpgradeRequired)):
		return fmt.Errorf("%w: %w", agent.ErrUpgradeRequired, err)
	}

	return fmt.Errorf("%w: %w", agent.ErrOffline, err)
}

// Fingerprint returns the hex SHA-256 of the PrivateKeyEnc of key, which
// changes with the passphrase.
func Fingerprint(key *api.UserKey) string {
	sum := sha256.Sum256([]byte(key.PrivateKeyEnc))

	return hex.EncodeToString(sum[:])
}

// sameKey reports whether id was unlocked from key as the API serves it now.
func sameKey(id *vault.Identity, key *api.UserKey) bool {
	return id.KeyID == key.ID && id.PublicKey == key.PublicKey && id.PrivateKeyEncSHA256 == Fingerprint(key)
}

// identityCache is the service.IdentityCache of the agent, over the vault.
// The core gives it a key ID only; the unlock tells it beforehand the whole
// active key (expect), so that it serves an identity only when the key ID,
// the public key and the fingerprint of PrivateKeyEnc all match, and stores
// them with the identity.
type identityCache struct {
	v *vault.Vault

	mu       sync.Mutex
	want     *api.UserKey
	loadErr  error
	storeErr error
}

var _ service.IdentityCache = (*identityCache)(nil)

// expect sets the key the next Load and Store are about, and clears the
// errors they recorded.
func (c *identityCache) expect(key *api.UserKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.want, c.loadErr, c.storeErr = key, nil, nil
}

// errs returns the errors of the vault since expect: the core only warns of
// them on its diagnostic output.
func (c *identityCache) errs() (load, store error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.loadErr, c.storeErr
}

// Load implements service.IdentityCache. A stored identity of another key,
// or of the same key under an older passphrase, is wiped (spec § 8.3).
func (c *identityCache) Load(keyID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.want == nil || c.want.ID != keyID {
		return "", nil
	}
	id, err := c.v.LoadIdentity()
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		c.loadErr = err

		return "", err
	}
	if !sameKey(id, c.want) {
		if err := c.v.DeleteIdentity(); err != nil {
			c.loadErr = err
		}

		return "", nil
	}

	return id.Secret, nil
}

// Store implements service.IdentityCache.
func (c *identityCache) Store(keyID, identity string, _ int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.want == nil || c.want.ID != keyID {
		c.storeErr = errors.New("identity of an unexpected key")

		return c.storeErr
	}
	c.storeErr = c.v.SaveIdentity(&vault.Identity{
		KeyID: c.want.ID, PublicKey: c.want.PublicKey, PrivateKeyEncSHA256: Fingerprint(c.want), Secret: identity,
	})

	return c.storeErr
}

// Session implements agent.Session.
type Session struct {
	b      *Backend
	oidc   config.OIDCConfig
	src    oauth2.TokenSource
	client *api.Client

	mu       sync.Mutex
	identity *age.HybridIdentity
	key      *vault.Identity // what was unlocked, without the secret
	tree     *vfs.FS
	mounter  mount.Mounter
}

var _ agent.Session = (*Session)(nil)

// Client returns the API client of the session.
func (s *Session) Client() *api.Client { return s.client }

// activeKey fetches the active key. A 401 makes the token source refresh
// the access token once (the login may have been revoked before it
// expired): a refresh the identity provider refuses is ErrSessionEnded.
func (s *Session) activeKey(ctx context.Context) (*api.UserKey, error) {
	key, err := s.client.GetActiveKey(ctx)
	var he *api.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusUnauthorized {
		if src, ok := s.src.(interface{ Expire() }); ok {
			src.Expire()
			key, err = s.client.GetActiveKey(ctx)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("active key: %w", classify(err))
	}

	return key, nil
}

// Unlock implements agent.Session, through service.ResolveUserIdentity and
// the identity cache: the identity comes from the vault when it holds the
// one of the active key; otherwise the passphrase decrypts PrivateKeyEnc
// (scrypt, about 256 MiB for a second) and the identity is stored.
func (s *Session) Unlock(ctx context.Context, passphrase []byte) error {
	key, err := s.activeKey(ctx)
	if err != nil {
		return err
	}
	if key == nil {
		return agent.ErrNoActiveKey
	}
	reader := func() (string, error) {
		if passphrase == nil {
			return "", agent.ErrNeedPassphrase
		}

		return string(passphrase), nil
	}
	cache := s.b.cache
	cache.expect(key)
	identity, err := service.ResolveUserIdentity(ctx, &config.Config{Keyring: config.KeyringConfig{Enabled: true}},
		key, reader)
	loadErr, storeErr := cache.errs()
	cache.expect(nil)
	switch {
	case errors.Is(err, agent.ErrNeedPassphrase) && loadErr != nil:
		return fmt.Errorf("%w: %w", agent.ErrVault, loadErr)
	case errors.Is(err, agent.ErrNeedPassphrase):
		return err
	case errors.Is(err, service.ErrWrongKeyPassphrase):
		return fmt.Errorf("%w: %w", agent.ErrWrongPassphrase, err)
	case err != nil:
		return fmt.Errorf("unlock: %w", err)
	}
	if storeErr != nil {
		// The drive is mounted all the same; the passphrase will be asked
		// again at the next start.
		s.b.logf("session: the identity could not be stored in the vault")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identity = identity
	s.key = &vault.Identity{KeyID: key.ID, PublicKey: key.PublicKey, PrivateKeyEncSHA256: Fingerprint(key)}

	return nil
}

// CheckKey implements agent.Session (spec § 8.3).
func (s *Session) CheckKey(ctx context.Context) error {
	key, err := s.activeKey(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	unlocked := s.key
	s.mu.Unlock()
	switch {
	case key == nil:
		return agent.ErrNoActiveKey
	case unlocked == nil:
		return nil
	case !sameKey(unlocked, key):
		return agent.ErrKeyChanged
	}

	return nil
}

// Mount implements agent.Session: the datarooms of the unlocked key, one
// folder each, on the first free drive from R:.
func (s *Session) Mount(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.identity == nil {
		return "", agent.ErrNeedPassphrase
	}
	if s.mounter != nil {
		return "", mount.ErrAlreadyMounted
	}
	logf := fusefs.SafeLogf(s.b.logf)
	tree := vfs.New(s.client, fusefs.TreeOptions(vfs.Options{
		Identity: s.identity,
		Logf:     logf,
		SpoolDir: s.b.cfg.SpoolDir,
	}))
	m := s.b.cfg.NewMounter(tree, logf)
	point, err := m.Mount(ctx, "")
	if err != nil {
		_ = tree.Close()

		return "", fmt.Errorf("mount: %w", mapMountError(err))
	}
	s.tree, s.mounter = tree, m

	return point, nil
}

// Unmount implements agent.Session.
func (s *Session) Unmount(ctx context.Context, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mounter == nil {
		s.identity, s.key = nil, nil

		return mount.ErrNotMounted
	}
	err := s.mounter.Unmount(ctx, force)
	if errors.Is(err, mount.ErrBusy) {
		return err
	}
	_ = s.tree.Close()
	s.tree, s.mounter, s.identity, s.key = nil, nil, nil, nil

	return err
}

// Revoke implements agent.Session: the end_session of the identity
// provider, with the stored refresh token.
func (s *Session) Revoke(ctx context.Context) error {
	tok, err := auth.Tokens().Load()
	if err != nil {
		return fmt.Errorf("revoke: %w", err)
	}
	if tok.RefreshToken == "" {
		return nil
	}
	if err := auth.Revoke(ctx, s.oidc, tok.RefreshToken, s.b.http); err != nil {
		return fmt.Errorf("revoke: %w", classify(err))
	}

	return nil
}

// Close implements agent.Session.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tree != nil {
		_ = s.tree.Close()
		s.tree, s.mounter = nil, nil
	}
	s.identity, s.key = nil, nil
}
