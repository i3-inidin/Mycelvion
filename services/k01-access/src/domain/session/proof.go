// How the application proves that a request comes from itself (K01 LLD part 4, 3).

package session

import (
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
)

// Proof returns the value that a request has to show when it changes something. It follows from the value
// of the session, which no page can read; a page of another site can read neither of them. Nobody can work
// out the value of the session from it.
func Proof(value string) string {
	derived, _ := hkdf.Key(sha256.New, []byte(value), nil, "k01 csrf", sha256.Size) // fails only for a longer one
	return base64.RawURLEncoding.EncodeToString(derived)
}

// Proves reports whether a request shows the proof that belongs to the value of its session.
func Proves(value, shown string) bool {
	return shown != "" && subtle.ConstantTimeCompare([]byte(shown), []byte(Proof(value))) == 1
}
