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

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/auth"
	"github.com/retyc/retyc-cli/core/config"
	"github.com/retyc/retyc-cli/core/service"
	"github.com/retyc/retyc-cli/core/vfs"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/buildinfo"
	"github.com/retyc/retyc-desktop/internal/mount"
	"github.com/retyc/retyc-desktop/internal/settings"
	"github.com/retyc/retyc-desktop/internal/transfer"
	"github.com/retyc/retyc-desktop/internal/unsent"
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
	// Settings returns the settings in force, read at each mount and
	// unmount; nil means settings.Defaults.
	Settings func() settings.Config
	// DefaultSpoolDir is the directory of the write spools when the
	// settings leave it empty; empty means the temporary directory.
	DefaultSpoolDir string
	// Drives remembers the letter of the last automatic mount; nil
	// remembers nothing.
	Drives DriveMemory
	// Unsent keeps the files of the drive that could not be sent; nil keeps
	// none.
	Unsent *unsent.Store
	// HTTPClient talks to the identity provider and the public login
	// configuration; nil means NewHTTPClient(UserAgent).
	HTTPClient *http.Client
	// NewMounter returns the mounter of a tree; nil means the mount of the
	// platform (WinFsp on Windows).
	NewMounter func(tree *vfs.FS, opts MountOptions) mount.Mounter
	// PollInterval replaces the polling interval of the device login when
	// positive (tests).
	PollInterval time.Duration
}

// MountOptions are what a mounter takes from the settings.
type MountOptions struct {
	// Logf receives the messages of the filesystem (names never).
	Logf       func(format string, args ...any)
	ReadOnly   bool
	LocalFiles []string
	// FirstDrive is the letter the search for a free drive starts from
	// ('R' or the one remembered).
	FirstDrive byte
	// OnAuthError is called when the mount meets a refusal of the login or
	// a decryption failure (fusefs.Options.OnAuthError).
	OnAuthError func()
	// Keep keeps a file that could not be sent (fusefs.Options.Keep).
	Keep func(unsent.File) unsent.Outcome
}

// DriveMemory remembers the letter of the last automatic mount, and the spool
// directories chosen in the settings: a file may wait there after they change.
type DriveMemory interface {
	LastDrive() string
	SetLastDrive(drive string)
	UseSpoolDir(dir string)
}

// NewHTTPClient returns the client of the requests made outside the API
// client: the public login configuration and the identity provider. It uses
// the transport of the core (api.BaseTransport: proxy, TLS roots) and, as the
// API client does, sends nothing over plain http but to this machine: the
// refresh token goes through it.
func NewHTTPClient(userAgent string) *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &api.UserAgentTransport{
			UserAgent: userAgent, Base: api.HTTPSOnly(api.BaseTransport(false)),
		},
		CheckRedirect: noDowngrade,
	}
}

// noDowngrade refuses a redirect from https to anything else, a local address
// included, which HTTPSOnly would let through.
func noDowngrade(req *http.Request, via []*http.Request) error {
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("%w: redirect from https", api.ErrPlainHTTP)
	}
	// The default of net/http, which setting CheckRedirect replaces.
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}

	return nil
}

// Backend implements agent.Backend.
type Backend struct {
	cfg   Config
	http  *http.Client
	cache *identityCache
	logf  func(format string, args ...any)

	mu        sync.Mutex
	apiURL    string
	oidc      *config.OIDCConfig
	webURL    string
	onSuspect func()
	onAccount func(email string)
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
	if cfg.Settings == nil {
		cfg.Settings = settings.Defaults
	}
	// A chosen spool_dir may be shared: the mount writes in the directory of
	// the agent in it.
	read := cfg.Settings
	cfg.Settings = func() settings.Config {
		c := read()
		if c.Mount.SpoolDir != "" {
			c.Mount.SpoolDir = settings.PrivateSpoolDir(c.Mount.SpoolDir)
		}

		return c
	}
	logf := cfg.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	b := &Backend{
		cfg: cfg, http: cfg.HTTPClient, cache: &identityCache{v: cfg.Vault}, logf: logf,
		apiURL: strings.TrimRight(cfg.APIURL, "/"),
	}
	cfg.Vault.SetLogf(logf)
	b.bindTokens()
	auth.SetTokenStore(vault.TokenStore{V: cfg.Vault})
	service.SetIdentityCache(b.cache)

	return b
}

// APIURL returns the API the backend talks to.
func (b *Backend) APIURL() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.apiURL
}

// SetAPIURL changes the API, for the sessions to come: call it logged out.
func (b *Backend) SetAPIURL(u string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.apiURL = strings.TrimRight(u, "/")
	b.oidc, b.webURL = nil, ""
	b.bindTokens()
}

// bindTokens makes the vault give the stored login to b.apiURL only. A login of
// a version that did not record its API is taken for one of the production API,
// which may be sent it whatever it is for; for any other API, nothing tells that
// the settings did not change since, and the user signs in again. b.mu is held,
// or b is new.
func (b *Backend) bindTokens() {
	origin := apiOrigin(b.apiURL)
	b.cfg.Vault.BindTokens(origin, origin == apiOrigin(buildinfo.ProdAPIBaseURL))
}

// apiOrigin returns the origin of raw: scheme, host and port, in one spelling.
func apiOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw // no URL of the settings; it still equals itself only
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[scheme]
	}

	return scheme + "://" + net.JoinHostPort(host, port)
}

// SetOnSuspect sets the function called when the mount meets an
// authentication or decryption error (agent.CheckSoon).
func (b *Backend) SetOnSuspect(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onSuspect = fn
}

// SetOnAccount sets the function called when the e-mail of the account
// becomes known after the agent may already be Mounted or Ready
// (agent.SetAccount).
func (b *Backend) SetOnAccount(fn func(email string)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onAccount = fn
}

// accountKnown calls the function of SetOnAccount.
func (b *Backend) accountKnown(email string) {
	b.mu.Lock()
	fn := b.onAccount
	b.mu.Unlock()
	if fn != nil {
		fn(email)
	}
}

// suspect calls the function of SetOnSuspect.
func (b *Backend) suspect() {
	b.mu.Lock()
	fn := b.onSuspect
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// ApplyLive applies the settings that take effect at once: the bounds on
// concurrent requests of the core (process-wide).
func ApplyLive(c settings.Config) {
	service.SetConcurrency(config.ConcurrencyConfig{
		List: c.API.Concurrency.List, Upload: c.API.Concurrency.Upload, Download: c.API.Concurrency.Download,
	})
}

// webPageAllowed reports whether raw may be opened in the browser: https,
// or http on the local machine.
func webPageAllowed(raw string) bool {
	u, err := url.Parse(raw)

	return err == nil && u.Host != "" && settings.WebURLAllowed(u)
}

// checkEndpoints refuses a configuration with an endpoint that is not https,
// or http on the local machine: codes and refresh tokens are sent to them.
func checkEndpoints(c *config.OIDCConfig) error {
	ok := webPageAllowed(c.DeviceAuthURL) && webPageAllowed(c.TokenURL) &&
		(c.EndSessionURL == "" || webPageAllowed(c.EndSessionURL)) // optional
	if !ok {
		return errors.New("an endpoint of the identity provider is not an https URL")
	}

	return nil
}

// oidcConfig returns the OIDC configuration of the API, with OfflineScope
// added. It is fetched once.
func (b *Backend) oidcConfig(ctx context.Context) (config.OIDCConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.oidc != nil {
		return *b.oidc, nil
	}
	cfg, err := api.FetchOIDCConfig(ctx, b.apiURL, b.http)
	if err != nil {
		return config.OIDCConfig{}, fmt.Errorf("OIDC configuration: %w", classifyConfig(err))
	}
	if err := checkEndpoints(cfg); err != nil {
		return config.OIDCConfig{}, fmt.Errorf("OIDC configuration: %w", err)
	}
	if !slices.Contains(cfg.Scopes, OfflineScope) {
		cfg.Scopes = append(slices.Clone(cfg.Scopes), OfflineScope)
	}
	b.oidc = cfg
	b.cfg.Vault.SetIssuer(cfg.Issuer)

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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.APIURL()+"/login/config/public", nil)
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
	if !webPageAllowed(pub.WebURL) {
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

		return nil, vaultError(err)
	}
	ApplyLive(b.cfg.Settings())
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
	s := &Session{b: b, oidc: oidc, src: src, apiURL: b.APIURL()}
	s.client = s.newClient(b.cfg.Settings())

	return s
}

// newClient returns a client of the API over the token source of s, with
// the settings c (unsafe_write, retry).
func (s *Session) newClient(c settings.Config) *api.Client {
	return api.New(s.apiURL, s.b.cfg.UserAgent, s.src, false,
		api.WithUnsafeWrite(c.API.UnsafeWrite),
		api.WithRetry(c.API.Retry.MaxWait.D(), c.API.Retry.MaxAttempts))
}

// StartLogin implements agent.Backend: a device login (RFC 8628) asking for
// an offline token.
func (b *Backend) StartLogin(ctx context.Context) (agent.Login, error) {
	// Before the browser: the login could not be stored.
	if err := b.cfg.Vault.Ready(); err != nil {
		return nil, vaultError(err)
	}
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
	if !webPageAllowed(target) {
		return nil, errors.New("device login: the verification URL is not an https page")
	}

	return &deviceLogin{b: b, oidc: oidc, dar: dar, url: target}, nil
}

// RevokeStored implements agent.Backend.
func (b *Backend) RevokeStored(ctx context.Context) error {
	if tok, err := storedLogin(); tok == nil {
		return err // no request without a login to revoke
	}
	oidc, err := b.oidcConfig(ctx)
	if err != nil {
		return err
	}
	// Read again: the vault now knows the identity provider it may go to.
	tok, err := storedLogin()
	if tok == nil {
		return err
	}
	if err := auth.Revoke(ctx, oidc, tok.RefreshToken, b.http); err != nil {
		return fmt.Errorf("revoke: %w", classify(err))
	}

	return nil
}

// storedLogin returns the stored token that can be revoked, nil when there is
// none. The error tells that a login may be there that cannot be read.
func storedLogin() (*oauth2.Token, error) {
	tok, err := auth.Tokens().Load()
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("revoke: %w", classify(err))
	case tok.RefreshToken == "":
		return nil, nil
	}

	return tok, nil
}

// AskVaultAgain implements agent.Backend.
func (b *Backend) AskVaultAgain() { b.cfg.Vault.AskAgain() }

// AbandonVault implements agent.Backend.
func (b *Backend) AbandonVault() { b.cfg.Vault.Abandon() }

// ForgetIdentity implements agent.Backend.
func (b *Backend) ForgetIdentity() error {
	if err := b.cfg.Vault.DeleteIdentity(); err != nil {
		return vaultError(err)
	}

	return nil
}

// ForgetAll implements agent.Backend.
func (b *Backend) ForgetAll() error {
	err := b.cfg.Vault.Wipe()
	if errors.Is(err, vault.ErrUnavailable) {
		return vaultError(err)
	}
	if err != nil {
		// No secret is left: the user is logged out. The key goes at the next
		// wipe, at the latest at the next start without a login (on Linux, at
		// the next logout).
		b.logf("session: %v", err)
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
		if ctx.Err() != nil {
			// Approved as the login was abandoned: ended, not stored.
			l.revoke(tok)

			return nil, ctx.Err()
		}
		if err := auth.Tokens().Save(tok); err != nil {
			return nil, vaultError(fmt.Errorf("storing the login: %w", err))
		}

		return l.b.newSession(l.oidc, tok), nil
	}
}

// revoke ends the login of tok on the identity provider, best effort.
func (l *deviceLogin) revoke(tok *oauth2.Token) {
	if tok.RefreshToken == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := auth.Revoke(ctx, l.oidc, tok.RefreshToken, l.b.http); err != nil {
		l.b.logf("session: revoke of an abandoned login failed")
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

// vaultError returns err, a failure of the vault, as the agent knows it.
func vaultError(err error) error {
	if errors.Is(err, vault.ErrNoKeyring) {
		return fmt.Errorf("%w: %w: %w", agent.ErrVault, agent.ErrNoKeyring, err)
	}
	if errors.Is(err, vault.ErrOtherKeyring) {
		return fmt.Errorf("%w: %w: %w", agent.ErrVault, agent.ErrOtherKeyring, err)
	}

	return fmt.Errorf("%w: %w", agent.ErrVault, err)
}

// classify maps an error of the core to the errors of package agent, keeping
// it in the chain. The order matters: a failing vault is also ErrNoToken
// (auth.ErrTokenStore and vault.ErrUnavailable are checked first), and a
// refusal of the login reaches the API client wrapped in a *url.Error.
//
// Only a refusal the identity provider states makes the session end (and
// the vault wiped): invalid_grant (auth.ErrNoRefreshToken), or another OAuth
// error code it answered with a 4xx. A 4xx without an OAuth code comes from
// whatever stands in between (a proxy, a gateway): the agent is Offline and
// tries again, nothing wiped.
func classify(err error) error {
	var he *api.HTTPError
	var re *auth.RefreshError
	var ne net.Error
	var ue *url.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrTokenStore), errors.Is(err, vault.ErrUnavailable):
		return vaultError(err)
	case errors.Is(err, auth.ErrNoToken):
		return fmt.Errorf("%w: %w", agent.ErrNotLoggedIn, err)
	case errors.Is(err, auth.ErrNoRefreshToken):
		return fmt.Errorf("%w: %w", agent.ErrSessionEnded, err)
	case errors.As(err, &re):
		if re.Code != "" && auth.IsPermanent(err) {
			return fmt.Errorf("%w: %w", agent.ErrSessionEnded, err)
		}

		return fmt.Errorf("%w: %w", agent.ErrOffline, err)
	case errors.As(err, &he):
		switch {
		case he.Status == http.StatusUpgradeRequired:
			return fmt.Errorf("%w: %w", agent.ErrUpgradeRequired, err)
		case he.Status >= http.StatusInternalServerError, he.Status == http.StatusTooManyRequests,
			he.Status == http.StatusRequestTimeout:
			return fmt.Errorf("%w: %w", agent.ErrOffline, err)
		}

		return err
	case errors.As(err, &ne), errors.As(err, &ue), errors.Is(err, context.DeadlineExceeded):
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
	lent     *age.HybridIdentity
	lentID   string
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

// lend serves the identity id of the key keyID, unlocked by the session, to
// what the core does outside an unlock (the reception of a transfer), until
// takeBack. The vault may not hold it, when it could not be stored.
func (c *identityCache) lend(keyID string, id *age.HybridIdentity) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lentID, c.lent = keyID, id
}

// takeBack ends the loan of id, not the one of another session.
func (c *identityCache) takeBack(id *age.HybridIdentity) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lent == id {
		c.lentID, c.lent = "", nil
	}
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
	if c.lent != nil && c.lentID == keyID && c.want == nil {
		// The core checks that it is the one of the active key.
		return c.lent.String(), nil
	}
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
	apiURL string
	client *api.Client

	mu       sync.Mutex
	identity *age.HybridIdentity
	key      *vault.Identity // what was unlocked, without the secret
	// account is the e-mail of the account, for display; never logged.
	account string
	// fetching is set while fetchAccount runs.
	fetching bool
	tree     *vfs.FS
	mounter  mount.Mounter
}

var (
	_ agent.Session        = (*Session)(nil)
	_ agent.AccountSession = (*Session)(nil)
	_ agent.BusySession    = (*Session)(nil)
	_ transfer.Receiving   = (*Session)(nil)
)

// accountTimeout bounds one fetch of the account's e-mail.
const accountTimeout = 10 * time.Second

// accountRetries are the waits before the attempts of fetchAccount after the
// first: the e-mail is only shown, a few tries are enough.
var accountRetries = []time.Duration{30 * time.Second, 2 * time.Minute}

// TransferClient implements transfer.Session: a client of its own, with the
// settings in force now (retry), where the one of the session keeps those of
// the last mount.
func (s *Session) TransferClient() *api.Client { return s.newClient(s.b.cfg.Settings()) }

// Client returns the API client of the session.
func (s *Session) Client() *api.Client { return s.client }

// activeKey fetches the active key. A 401 makes the token source refresh
// the access token once (the login may have been revoked before it
// expired): a refresh the identity provider refuses is ErrSessionEnded,
// and so is a 401 that outlives a refresh that worked (the API no longer
// takes the login). A 403 is ErrForbidden: the API refuses the account.
func (s *Session) activeKey(ctx context.Context) (*api.UserKey, error) {
	key, err := s.client.GetActiveKey(ctx)
	if httpStatus(err) == http.StatusUnauthorized {
		if src, ok := s.src.(interface{ Expire() }); ok {
			src.Expire()
			key, err = s.client.GetActiveKey(ctx)
		}
	}
	switch httpStatus(err) {
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("active key: %w: %w", agent.ErrSessionEnded, err)
	case http.StatusForbidden:
		return nil, fmt.Errorf("active key: %w: %w", agent.ErrForbidden, err)
	}
	if err != nil {
		return nil, fmt.Errorf("active key: %w", classify(err))
	}

	return key, nil
}

// httpStatus returns the status of the API refusal in err, 0 when none.
func httpStatus(err error) int {
	if he, ok := errors.AsType[*api.HTTPError](err); ok {
		return he.Status
	}

	return 0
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
	if passphrase == nil && s.holds(key) {
		return nil
	}
	reader := func() (string, error) {
		if passphrase == nil {
			return "", agent.ErrNeedPassphrase
		}

		return string(passphrase), nil
	}
	cache := s.b.cache
	cache.expect(key)
	identity, err := service.ResolveUserIdentity(ctx, keyConfig(), key, reader)
	loadErr, storeErr := cache.errs()
	cache.expect(nil)
	switch {
	case errors.Is(err, agent.ErrNeedPassphrase) && loadErr != nil:
		return vaultError(loadErr)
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
	s.identity = identity
	s.key = &vault.Identity{KeyID: key.ID, PublicKey: key.PublicKey, PrivateKeyEncSHA256: Fingerprint(key)}
	cache.lend(key.ID, identity)
	s.mu.Unlock()
	s.startFetchAccount(ctx)

	return nil
}

// holds reports whether the session holds the identity of key.
func (s *Session) holds(key *api.UserKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.identity != nil && s.key != nil && sameKey(s.key, key)
}

// forgetKey forgets the unlocked key. mu is held.
func (s *Session) forgetKey() {
	s.b.cache.takeBack(s.identity)
	s.identity, s.key = nil, nil
}

// keyConfig makes the core look for the identity in the identity cache.
func keyConfig() *config.Config {
	return &config.Config{Keyring: config.KeyringConfig{Enabled: true}}
}

// lockedKey answers the core when it asks for the passphrase outside Unlock.
func lockedKey() (string, error) { return "", agent.ErrNeedPassphrase }

// OpenTransfer implements transfer.Receiving.
func (s *Session) OpenTransfer(ctx context.Context, id string) (*service.TransferInfoResult, error) {
	return service.GetTransferInfo(ctx, keyConfig(), s.TransferClient(), id, lockedKey)
}

// DownloadTransfer implements transfer.Receiving.
func (s *Session) DownloadTransfer(
	ctx context.Context, id, dir string, progress service.ProgressFn, onFile func(name string),
) error {
	_, err := service.DownloadTransfer(ctx, keyConfig(), s.TransferClient(),
		service.DownloadTransferParams{ShareID: id, OutputDir: dir, KeepTree: true, OnFile: onFile}, lockedKey, progress)

	return err
}

// Prepare implements agent.Session. The identity of the vault is compared
// with the active key and not kept in memory: only a transfer received needs
// it then (Unlock). One that cannot be read is left where it is, and does not stop the
// session.
func (s *Session) Prepare(ctx context.Context) error {
	key, err := s.activeKey(ctx)
	if err != nil {
		return err
	}
	if key == nil {
		// An identity still stored is one of a key that is gone.
		if err := s.b.ForgetIdentity(); err != nil {
			s.b.logf("session: the identity of a former key could not be wiped")
		}

		return agent.ErrNoActiveKey
	}
	id, err := s.b.cfg.Vault.LoadIdentity()
	switch {
	case errors.Is(err, os.ErrNotExist):
		id = nil
	case err != nil:
		s.b.logf("session: the stored identity could not be read")
		id = nil
	default:
		id.Secret = ""
		if !sameKey(id, key) {
			if err := s.b.ForgetIdentity(); err != nil {
				// Still known below: CheckKey reports the change, and the
				// agent tries to wipe it again.
				s.b.logf("session: the identity of a former key could not be wiped")
			} else {
				id = nil
			}
		}
	}
	if !s.holds(key) {
		s.mu.Lock()
		s.forgetKey()
		s.key = id
		s.mu.Unlock()
	}
	s.startFetchAccount(ctx)

	return nil
}

// startFetchAccount fetches the e-mail of the account unless it is known or
// being fetched. In the background: nothing waits for a display detail.
func (s *Session) startFetchAccount(ctx context.Context) {
	s.mu.Lock()
	fetch := s.account == "" && !s.fetching
	s.fetching = s.fetching || fetch
	s.mu.Unlock()
	if fetch {
		go s.fetchAccount(context.WithoutCancel(ctx))
	}
}

// fetchAccount gets the e-mail of the account (GET /user/me), with a few
// retries, and hands it to the backend's SetOnAccount function. Best effort.
func (s *Session) fetchAccount(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.fetching = false
		s.mu.Unlock()
	}()
	for attempt := 0; ; attempt++ {
		actx, cancel := context.WithTimeout(ctx, accountTimeout)
		me, err := s.client.GetMe(actx)
		cancel()
		if err == nil && me != nil && me.Email != "" {
			s.mu.Lock()
			s.account = me.Email
			s.mu.Unlock()
			s.b.accountKnown(me.Email)

			return
		}
		if attempt >= len(accountRetries) {
			s.b.logf("session: the account e-mail is unavailable")

			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(accountRetries[attempt]):
		}
	}
}

// Account implements agent.AccountSession.
func (s *Session) Account() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.account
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

// Close implements agent.Session. A tree whose mount is still stopping (an
// unmount that gave up waiting) is left open: closing it would cancel the
// uploads in flight; the process ends with them.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tree != nil {
		if st, _ := s.mounter.State(); st == mount.Unmounting {
			s.b.logf("session: the drive is still stopping at close")
		} else {
			_ = s.tree.Close()
		}
		s.tree, s.mounter = nil, nil
	}
	s.forgetKey()
}
