// The keys with which the small IDM signs.

package idmtest

import (
	"crypto"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"math/big"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// The algorithms with which the small IDM can sign: the usual one, and one that lasts.
const (
	RS256   = "RS256"
	MLDSA65 = "ML-DSA-65"
)

// signer signs id_tokens with one key.
type signer struct {
	id, algorithm string
	// public is the key in the form of a key set.
	public any
	raw    func(message []byte) ([]byte, error)
}

// newSigner makes a key for an algorithm.
func newSigner(t *testing.T, algorithm string) *signer {
	t.Helper()
	made := &signer{id: rand.Text(), algorithm: algorithm}
	var err error
	if algorithm == RS256 {
		err = made.classical()
	} else {
		err = made.postQuantum()
	}
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// classical makes an RSA key.
func (s *signer) classical() error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	s.public = map[string]any{
		"kty": "RSA", "use": "sig", "alg": RS256, "kid": s.id, "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}
	s.raw = func(message []byte) ([]byte, error) {
		digest := sha256.Sum256(message)
		return rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	}
	return nil
}

// postQuantum makes an ML-DSA key.
func (s *signer) postQuantum() error {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return err
	}
	s.raw = func(message []byte) ([]byte, error) { return key.Sign(nil, message, crypto.Hash(0)) }
	s.public, err = jose.NewPublicKey(s.id, key.PublicKey())
	return err
}

// sign returns a compact JWS (RFC 7515) with the header changed as asked.
func (s *signer) sign(change func(map[string]any), claims map[string]any) (string, error) {
	header, errHeader := json.Marshal(changed(change, map[string]any{"typ": "JWT", "alg": s.algorithm, "kid": s.id}))
	payload, errPayload := json.Marshal(claims)
	message := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	signature, errSignature := s.raw([]byte(message))
	return message + "." + base64.RawURLEncoding.EncodeToString(signature),
		errors.Join(errHeader, errPayload, errSignature)
}
