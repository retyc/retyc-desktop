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
	// adopt is set when a token stored before the bindings is for Origin.
	adopt bool
}

// storedToken is the content of the token file. The versions before the binding
// wrote, and read, the token alone.
type storedToken struct {
	oauth2.Token

	Origin string `json:"api_origin,omitempty"`
	Issuer string `json:"issuer,omitempty"`
}

// BindTokens makes the vault keep the tokens for the API of origin, and give
// back no other: one stored for another API is erased and reads as no login.
// adopt tells whether a token without an origin, which an older version stored,
// is taken for one of this API or erased as well.
//
// The issuer is unknown again until SetIssuer.
func (v *Vault) BindTokens(origin string, adopt bool) {
	v.bindMu.Lock()
	defer v.bindMu.Unlock()
	v.bind = binding{Origin: origin, adopt: adopt}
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
	switch {
	case b.Origin == "":
		return true
	case tok.Origin == "":
		return b.adopt
	}

	return tok.Origin == b.Origin && (tok.Issuer == "" || b.Issuer == "" || tok.Issuer == b.Issuer)
}

// LoadToken returns the login token; an error wrapping os.ErrNotExist when
// there is none for the API of BindTokens.
func (v *Vault) LoadToken() (*oauth2.Token, error) {
	var tok storedToken
	if err := v.load(tokenFile, &tok); err != nil {
		return nil, err
	}
	b := v.binding()
	if !b.accepts(&tok) {
		v.logf("vault: the stored login is for another API, erased")
		if err := v.DeleteToken(); err != nil {
			v.logf("vault: it could not be: %v", err)
		}

		return nil, fmt.Errorf("vault %s: for another API: %w", tokenFile, os.ErrNotExist)
	}
	if b.Origin != "" && tok.Origin == "" {
		// From now on it is bound, whatever the settings become.
		if err := v.SaveToken(&tok.Token); err != nil {
			v.logf("vault: the stored login could not be bound to its API: %v", err)
		}
	}

	return &tok.Token, nil
}

// SaveToken replaces the login token, for the API of BindTokens.
func (v *Vault) SaveToken(tok *oauth2.Token) error {
	b := v.binding()

	return v.save(tokenFile, storedToken{Token: *tok, Origin: b.Origin, Issuer: b.Issuer})
}
