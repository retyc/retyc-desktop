package session

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/retyc/retyc-cli/core/api"
	"github.com/retyc/retyc-cli/core/crypto"

	"github.com/retyc/retyc-desktop/internal/agent"
)

// serveTransfer adds to idp a transfer received by its user, with one file.
func serveTransfer(t *testing.T, idp *fakeIDP) {
	t.Helper()
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	seal := func(text, public string) string {
		enc, err := crypto.EncryptStringForKeys(text, []string{public})
		if err != nil {
			t.Error(err)
		}

		return enc
	}
	public := key.Recipient().String()
	secret, message, name := seal(key.String(), idp.key.PublicKey), seal("Bonjour", public), seal("dir/a.txt", public)
	next := idp.srv.Config.Handler
	mux := http.NewServeMux()
	mux.HandleFunc("GET /share/s1/details", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(api.ErrorCodeHeader, api.CodeShareForbidden)
		w.WriteHeader(http.StatusForbidden)
	})
	mux.HandleFunc("GET /share/s1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "s1", "status": "active", "message_enc": message,
			"session_private_key_enc": secret, "session_public_key": public,
		})
	})
	mux.HandleFunc("GET /share/s1/files", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, api.TransferFilePage{
			Total: 1, Page: 1, Pages: 1,
			Items: []api.TransferFile{{ID: "f1", NameEnc: name, OriginalSize: 5, ChunkCount: 1}},
		})
	})
	mux.HandleFunc("GET /file/f1/0", func(w http.ResponseWriter, _ *http.Request) {
		chunk, err := crypto.EncryptBinaryForKey([]byte("hello"), public)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(chunk)
	})
	mux.Handle("/", next)
	idp.srv.Config.Handler = mux
}

func TestReceiveATransfer(t *testing.T) {
	idp := newFakeIDP(t)
	serveTransfer(t, idp)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := s.Prepare(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := s.Unlock(ctx(t), nil); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("Unlock without a stored key = %v", err)
	}
	if _, err := s.OpenTransfer(ctx(t), "s1"); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("OpenTransfer while locked = %v", err)
	}
	if err := s.Unlock(ctx(t), []byte(passphrase)); err != nil {
		t.Fatal(err)
	}
	info, err := s.OpenTransfer(ctx(t), "s1")
	if err != nil || info.Message != "Bonjour" || len(info.Files) != 1 || info.Files[0].Name != "dir/a.txt" {
		t.Fatalf("OpenTransfer = %+v, %v", info, err)
	}
	dir, got, names := t.TempDir(), 0, []string(nil)
	if err := s.DownloadTransfer(ctx(t), "s1", dir, func(_ string, n int, _ int64) { got += n },
		func(name string) { names = append(names, name) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"dir/a.txt"}) {
		t.Errorf("complete = %v", names)
	}
	//nolint:gosec // G304: a file of the test
	if b, err := os.ReadFile(filepath.Join(dir, "dir", "a.txt")); err != nil || string(b) != "hello" || got != 5 {
		t.Fatalf("file = %q, %v, progress %d", b, err, got)
	}

	// Once more ready (back online), the key stays; it goes with a key check
	// that finds it changed, and with the session.
	if err := s.Prepare(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenTransfer(ctx(t), "s1"); err != nil {
		t.Fatalf("OpenTransfer after Prepare = %v", err)
	}
	s.Close()
	if _, err := s.OpenTransfer(ctx(t), "s1"); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("OpenTransfer after Close = %v", err)
	}

	// The next start takes the key from the vault, without a passphrase.
	as, err := e.backend.Resume(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	s = as.(*Session)
	if err := errors.Join(s.Prepare(ctx(t)), s.Unlock(ctx(t), nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenTransfer(ctx(t), "s1"); err != nil {
		t.Fatalf("OpenTransfer from the vault = %v", err)
	}
	idp.setPassphrase("another one")
	if err := s.Unlock(ctx(t), nil); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Fatalf("Unlock after a change = %v", err)
	}
	if err := s.Unlock(ctx(t), []byte(passphrase)); !errors.Is(err, agent.ErrWrongPassphrase) {
		t.Fatalf("Unlock with the former passphrase = %v", err)
	}
	if err := s.Unlock(ctx(t), []byte("another one")); err != nil {
		t.Fatal(err)
	}
}

// A session that ends does not take back the key that the next one lent.
func TestLentKeyOfTheNextSession(t *testing.T) {
	idp := newFakeIDP(t)
	serveTransfer(t, idp)
	e := newEnv(t, idp, nil)
	former := e.login(t)
	if err := errors.Join(former.Prepare(ctx(t)), former.Unlock(ctx(t), []byte(passphrase))); err != nil {
		t.Fatal(err)
	}
	next := e.login(t)
	if err := errors.Join(next.Prepare(ctx(t)), next.Unlock(ctx(t), nil)); err != nil {
		t.Fatal(err)
	}
	former.Close()
	if _, err := next.OpenTransfer(ctx(t), "s1"); err != nil {
		t.Errorf("OpenTransfer = %v", err)
	}
	next.Close()
	if _, err := next.OpenTransfer(ctx(t), "s1"); !errors.Is(err, agent.ErrNeedPassphrase) {
		t.Errorf("OpenTransfer after Close = %v", err)
	}
}

// The passphrase is asked once even when the vault cannot keep the key.
func TestReceiveWithoutTheVault(t *testing.T) {
	idp := newFakeIDP(t)
	serveTransfer(t, idp)
	e := newEnv(t, idp, nil)
	s := e.login(t)
	if err := errors.Join(s.Prepare(ctx(t)), s.Unlock(ctx(t), []byte(passphrase)), e.vault.DeleteIdentity()); err != nil {
		t.Fatal(err)
	}
	if err := s.Unlock(ctx(t), nil); err != nil {
		t.Fatalf("Unlock = %v", err)
	}
	if _, err := s.OpenTransfer(ctx(t), "s1"); err != nil {
		t.Fatalf("OpenTransfer = %v", err)
	}
	if log := e.log.String(); strings.Contains(log, "a.txt") {
		t.Errorf("the log names a file: %s", log)
	}
}
