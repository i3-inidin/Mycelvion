// Package checkpointtest signs checkpoints in tests, with keys that exist only there. It takes the
// place of K18.
package checkpointtest

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// Signer has the two keys of one version. It implements jose.DualSigner.
type Signer struct {
	// Keys are the public keys, first the classical and then the post-quantum one.
	Keys []jose.PublicKey

	edwards     ed25519.PrivateKey
	postQuantum *mldsa.PrivateKey
}

// New makes the keys of a version.
func New(t *testing.T, version string) *Signer {
	t.Helper()
	_, edwards, errEdwards := ed25519.GenerateKey(rand.Reader)
	postQuantum, errPostQuantum := mldsa.GenerateKey(mldsa.MLDSA65())
	if err := errors.Join(errEdwards, errPostQuantum); err != nil {
		t.Fatal(err)
	}
	return &Signer{
		Keys: []jose.PublicKey{
			Describe(t, "k13.checkpoint/classical@"+version, edwards.Public()),
			Describe(t, "k13.checkpoint/post-quantum@"+version, postQuantum.PublicKey()),
		},
		edwards: edwards, postQuantum: postQuantum,
	}
}

// Describe returns a public key under an identifier.
func Describe(t *testing.T, identifier string, key crypto.PublicKey) jose.PublicKey {
	t.Helper()
	described, err := jose.NewPublicKey(identifier, key)
	if err != nil {
		t.Fatal(err)
	}
	return described
}

// Publish returns the key set of K18 with the given keys.
func Publish(t *testing.T, keys ...jose.PublicKey) jose.KeySet {
	t.Helper()
	set, err := jose.NewKeySet(keys...)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// SigningKeys implements jose.DualSigner.
func (s *Signer) SigningKeys(context.Context) (classical, postQuantum jose.KeyInfo, err error) {
	return jose.KeyInfo{KeyID: s.Keys[0].KeyID, Algorithm: s.Keys[0].Algorithm},
		jose.KeyInfo{KeyID: s.Keys[1].KeyID, Algorithm: s.Keys[1].Algorithm}, nil
}

// SignBoth implements jose.DualSigner.
func (s *Signer) SignBoth(_ context.Context, request jose.DualRequest) (classical, postQuantum []byte, err error) {
	postQuantum, err = s.postQuantum.Sign(nil, request.PostQuantumInput, crypto.Hash(0))
	return ed25519.Sign(s.edwards, request.ClassicalInput), postQuantum, err
}

// Note returns the signed note of a checkpoint.
func (s *Signer) Note(t *testing.T, of checkpoint.Checkpoint) []byte {
	t.Helper()
	signed, _, err := checkpoint.Sign(t.Context(), s, Publish(t, s.Keys...), of)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}
