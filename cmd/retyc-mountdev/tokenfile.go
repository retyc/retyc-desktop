package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/oauth2"
)

// tokenFile is an auth.TokenStore over a token.json at an explicit path, in
// the format retyc-cli writes (config.TokenFile, whose path comes from the
// config directory of the CLI, which the desktop does not rely on).
type tokenFile struct {
	path string
}

// Load reads the token; an error wrapping os.ErrNotExist when there is none.
func (s tokenFile) Load() (*oauth2.Token, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("reading the token file: %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(b, &tok); err != nil {
		// The content is a secret: the error does not quote it.
		return nil, errors.New("the token file is not a JSON token")
	}

	return &tok, nil
}

// Save replaces the token, mode 0600, through a temporary file renamed over
// the old one, so that an interrupted write never leaves half a token.
func (s tokenFile) Save(tok *oauth2.Token) error {
	b, err := json.Marshal(tok) //nolint:gosec // G117: storing the token is the purpose
	if err != nil {
		return fmt.Errorf("encoding the token: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".token-*.json")
	if err != nil {
		return fmt.Errorf("writing the token: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		_ = tmp.Close()

		return fmt.Errorf("writing the token: %w", err)
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("writing the token: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing the token: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("writing the token: %w", err)
	}

	return nil
}

// Delete removes the token; none is no error.
func (s tokenFile) Delete() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing the token: %w", err)
	}

	return nil
}
