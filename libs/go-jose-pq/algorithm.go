// Signature algorithms by their JOSE names, and verification with a public key.

package jose

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"math/big"
	"slices"
)

// Algorithm is a signature algorithm by its registered JOSE name (contract k18.key-service.v1).
type Algorithm string

// The algorithms of the key service. ES256, ES384 and EdDSA appear only as the classical half of a
// SignatureSet or as registered exceptions (guideline 7.6).
const (
	MLDSA65 Algorithm = "ML-DSA-65"
	MLDSA87 Algorithm = "ML-DSA-87"
	ES256   Algorithm = "ES256"
	ES384   Algorithm = "ES384"
	EdDSA   Algorithm = "EdDSA"
)

// ErrSignature is returned when a signature does not verify. It does not say why.
var ErrSignature = errors.New("signature is not valid")

// IsPostQuantum reports whether the algorithm resists quantum computers.
func (a Algorithm) IsPostQuantum() bool {
	return a == MLDSA65 || a == MLDSA87
}

// isKnown reports whether the package can verify the algorithm.
func (a Algorithm) isKnown() bool {
	return slices.Contains([]Algorithm{MLDSA65, MLDSA87, ES256, ES384, EdDSA}, a)
}

// Verify checks a signature over a message. ECDSA signatures have the JWS form r || s.
func (k PublicKey) Verify(message, signature []byte) error {
	valid := false
	switch key := k.key.(type) {
	case *mldsa.PublicKey:
		valid = mldsa.Verify(key, message, signature, nil) == nil
	case ed25519.PublicKey:
		valid = ed25519.Verify(key, message, signature)
	case *ecdsa.PublicKey:
		valid = verifyECDSA(key, k.Algorithm, message, signature)
	}
	if !valid {
		return ErrSignature
	}
	return nil
}

// verifyECDSA checks a signature in the form r || s (RFC 7518, 3.4).
func verifyECDSA(key *ecdsa.PublicKey, algorithm Algorithm, message, signature []byte) bool {
	digest, size := digestFor(algorithm, message)
	if len(signature) != 2*size {
		return false
	}
	r := new(big.Int).SetBytes(signature[:size])
	s := new(big.Int).SetBytes(signature[size:])
	return ecdsa.Verify(key, digest, r, s)
}

// digestFor returns the hash an ECDSA algorithm signs and the size of its curve in bytes.
func digestFor(algorithm Algorithm, message []byte) ([]byte, int) {
	if algorithm == ES384 {
		digest := sha512.Sum384(message)
		return digest[:], 48
	}
	digest := sha256.Sum256(message)
	return digest[:], 32
}
