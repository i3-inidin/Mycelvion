// What the server gets instead of a password.

package databases

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

const (
	// passwordBytes is how much of the randomness of the operating system is in a password: 256 bits.
	passwordBytes = 32
	saltBytes     = 16
	// iterations is what PostgreSQL uses itself. They slow down whoever guesses passwords that people have
	// thought of; nobody guesses 256 random bits, however fast they are.
	iterations = 4096
)

// newPassword returns a password that nobody has thought of. It has only letters and digits, so no program
// has to change it before it uses it.
func newPassword() string {
	random := make([]byte, passwordBytes)
	_, _ = rand.Read(random) // it never fails: without randomness the program ends
	return hex.EncodeToString(random)
}

// isOwn says whether a password is a whole one of newPassword.
func isOwn(password string) bool {
	random, err := hex.DecodeString(password)
	return err == nil && len(random) == passwordBytes && hex.EncodeToString(random) == password
}

// verifier returns what PostgreSQL keeps of a password for SCRAM-SHA-256, in the form of RFC 5803. With it
// the server recognises the password, but nobody can sign in with it. PostgreSQL would make it itself from
// the password in the statement, which could then be read in the log of the server.
func verifier(password string, salt []byte) (string, error) {
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("make the verifier of a password: %w", err)
	}
	stored := sha256.Sum256(sign(salted, "Client Key"))
	encode := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s",
		iterations, encode(salt), encode(stored[:]), encode(sign(salted, "Server Key"))), nil
}

// newSalt returns the salt of one verifier.
func newSalt() []byte {
	salt := make([]byte, saltBytes)
	_, _ = rand.Read(salt) // as above
	return salt
}

// sign returns the HMAC of a name with a key, as RFC 5802 derives the two keys of a login.
func sign(key []byte, name string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(name))
	return mac.Sum(nil)
}
