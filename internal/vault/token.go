package vault

import (
	"fmt"
	"os"

	"golang.org/x/oauth2"
)

// binding tells which service a login token is for.
type binding struct {
	// Origin is the origin of the API; empty when nothing is checked.
	Origin string
	// Issuer is the identity provider of the API; empty until known.
	Issuer string
}

// storedToken is the content of the token file.
type storedToken struct {
	oauth2.Token

	Origin string `json:"api_origin,omitempty"`
	Issuer string `json:"issuer,omitempty"`
}

// BindTokens makes the vault keep the tokens for the API of origin, and give
// back no other: one stored for another API, or for none, is erased and reads as
// no login.
//
// The issuer is unknown again until SetIssuer.
func (v *Vault) BindTokens(origin string) {
	v.bindMu.Lock()
	defer v.bindMu.Unlock()
	v.bind = binding{Origin: origin}
}

// SetIssuer adds the identity provider of the API to what BindTokens checks.
func (v *Vault) SetIssuer(issuer string) {
	v.bindMu.Lock()
	defer v.bindMu.Unlock()
	v.bind.Issuer = issuer
}

func (v *Vault) binding() binding {
	v.bindMu.Lock()
	defer v.bindMu.Unlock()

	return v.bind
}

// accepts reports whether tok may be given to the service of b.
func (b binding) accepts(tok *storedToken) bool {
	if b.Origin == "" {
		return true
	}

	return tok.Origin == b.Origin && (tok.Issuer == "" || b.Issuer == "" || tok.Issuer == b.Issuer)
}

// LoadToken returns the login token; an error wrapping os.ErrNotExist when
// there is none for the API of BindTokens. What it erases is what it read,
// never a token saved meanwhile.
func (v *Vault) LoadToken() (*oauth2.Token, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var tok storedToken
	if err := v.loadLocked(tokenFile, &tok); err != nil {
		return nil, err
	}
	if !v.binding().accepts(&tok) {
		v.logf("vault: the stored login is not known to be for this API, erased")
		if err := v.removeLocked(tokenFile); err != nil {
			v.logf("vault: it could not be: %v", err)
		}

		return nil, fmt.Errorf("vault %s: for another API: %w", tokenFile, os.ErrNotExist)
	}

	return &tok.Token, nil
}

// SaveToken replaces the login token, for the API of BindTokens.
func (v *Vault) SaveToken(tok *oauth2.Token) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	b := v.binding()
	if err := v.saveLocked(tokenFile, storedToken{Token: *tok, Origin: b.Origin, Issuer: b.Issuer}); err != nil {
		return err
	}
	v.dropOrphanLocked()

	return nil
}
