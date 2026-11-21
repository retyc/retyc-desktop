//go:build windows

package vault

import (
	"bytes"
	"testing"
)

func TestDPAPIRoundTrip(t *testing.T) {
	s := DPAPI{}
	plain := []byte("AGE-SECRET-KEY-PQ-1SECRET")
	sealed, err := s.Seal("identity.sealed", plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("SECRET")) {
		t.Fatal("sealed data holds the secret in clear")
	}
	got, err := s.Open("identity.sealed", sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if _, err := s.Open("token.sealed", sealed); err == nil {
		t.Fatal("a blob sealed for one purpose opened for another")
	}
}
