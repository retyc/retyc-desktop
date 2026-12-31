package transfer

import (
	"crypto/rand"
	"math/big"
	"strings"
)

// The format of the web application (shared/utils/passphrase.ts): the
// passphrase is read out or typed by the recipient, so it has no look-alike
// characters (0/O, 1/l/I) and comes in groups.
const (
	passphraseAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	passphraseGroups   = 5
	passphraseGroupLen = 4
)

// newPassphrase returns a random passphrase such as
// "k7Qm-x2Ph-9tRw-c4Ns-Ha3e", about 116 bits.
func newPassphrase() string {
	limit := big.NewInt(int64(len(passphraseAlphabet)))
	var b strings.Builder
	for i := range passphraseGroups * passphraseGroupLen {
		if i > 0 && i%passphraseGroupLen == 0 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			panic(err) // crypto/rand never fails
		}
		b.WriteByte(passphraseAlphabet[n.Int64()])
	}

	return b.String()
}
