package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/oauth2"

	"github.com/retyc/retyc-desktop/internal/agent"
	"github.com/retyc/retyc-desktop/internal/vault"
)

func TestAPIOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		"https://API.retyc.com":           "https://api.retyc.com:443",
		"https://api.retyc.com:443/v1":    "https://api.retyc.com:443",
		"https://api.retyc.com:8443":      "https://api.retyc.com:8443",
		"http://localhost":                "http://localhost:80",
		"https://api.retyc.com.evil.test": "https://api.retyc.com.evil.test:443",
	} {
		if got := apiOrigin(raw); got != want {
			t.Errorf("apiOrigin(%q) = %q, want %q", raw, got, want)
		}
	}
}

// api.base_url edited in config.yaml: the login of the former API is erased, and
// the new one gets no request at all.
func TestTokenOfAnotherAPI(t *testing.T) {
	first, second := newFakeIDP(t), newFakeIDP(t)
	e := newEnv(t, first, nil)
	e.login(t)
	if _, err := e.backend.Resume(ctx(t)); err != nil {
		t.Fatalf("Resume on the same API: %v", err)
	}
	next := newEnv(t, second, e.vault)
	if _, err := next.backend.Resume(ctx(t)); !errors.Is(err, agent.ErrNotLoggedIn) {
		t.Fatalf("Resume on another API = %v, want ErrNotLoggedIn", err)
	}
	if err := next.backend.RevokeStored(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if n := second.count(); n != 0 {
		t.Fatalf("%d requests to the other API", n)
	}
	// Back on the first one: it was erased.
	if _, err := newEnv(t, first, e.vault).backend.Resume(ctx(t)); !errors.Is(err, agent.ErrNotLoggedIn) {
		t.Fatalf("Resume after the erasure = %v", err)
	}
}

// The same API announces another identity provider: it does not get the token.
func TestTokenOfAnotherIssuer(t *testing.T) {
	for name, use := range map[string]func(b *Backend) error{
		"resume": func(b *Backend) error {
			_, err := b.Resume(ctx(t))
			if errors.Is(err, agent.ErrNotLoggedIn) {
				return nil
			}

			return errors.Join(errors.New("want ErrNotLoggedIn"), err)
		},
		"revoke": func(b *Backend) error { return b.RevokeStored(ctx(t)) },
	} {
		t.Run(name, func(t *testing.T) {
			idp := newFakeIDP(t)
			e := newEnv(t, idp, nil)
			e.vault.SetIssuer("https://former.test/realm")
			if err := e.vault.SaveToken(&oauth2.Token{AccessToken: "a", RefreshToken: refreshToken}); err != nil {
				t.Fatal(err)
			}
			if err := use(newEnv(t, idp, e.vault).backend); err != nil {
				t.Fatal(err)
			}
			idp.with(func(f *fakeIDP) {
				if len(f.revoked) != 0 {
					t.Error("the token was sent to the new identity provider")
				}
			})
			if _, err := e.vault.LoadToken(); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the token is still there: %v", err)
			}
		})
	}
}

// A login stored before its API was recorded serves the production API only.
func TestTokenWithoutOrigin(t *testing.T) {
	for api, adopted := range map[string]bool{
		"https://api.retyc.com/":  true,
		"https://api.evil.test":   false,
		"http://api.retyc.com":    false,
		"https://api.retyc.com:1": false,
	} {
		v := vault.New(filepath.Join(t.TempDir(), "vault"), newSealer(t))
		if err := v.SaveToken(&oauth2.Token{RefreshToken: refreshToken}); err != nil {
			t.Fatal(err)
		}
		New(Config{APIURL: api, Vault: v})
		tok, err := v.LoadToken()
		if adopted && (err != nil || tok.RefreshToken != refreshToken) || !adopted && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: LoadToken = %v, want adopted: %t", api, err, adopted)
		}
		// Bound from then on.
		New(Config{APIURL: "https://api.evil.test", Vault: v})
		if _, err := v.LoadToken(); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: then served to another API: %v", api, err)
		}
	}
}
