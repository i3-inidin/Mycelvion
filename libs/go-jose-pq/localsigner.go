// Signers with keys in this process, and the external μ for keys in the key service.

package jose

import (
	"context"
	"crypto"
	"crypto/mldsa"
	"crypto/sha3"
	"fmt"
)

// LocalSigner signs with an ML-DSA-65 key that never leaves the process. It is for keys a component
// makes for itself, such as its DPoP key; every other key lives in the key service (guideline 6.3).
type LocalSigner struct {
	private *mldsa.PrivateKey
	public  PublicKey
}

// GenerateLocalSigner creates a new key in memory. Its identifier is its thumbprint.
func GenerateLocalSigner() (*LocalSigner, error) {
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return nil, fmt.Errorf("generate ML-DSA-65 key: %w", err)
	}
	return NewLocalSigner("", private)
}

// NewLocalSigner uses an existing key. Without an identifier the key gets its thumbprint.
func NewLocalSigner(keyID string, private *mldsa.PrivateKey) (*LocalSigner, error) {
	public, err := NewPublicKey(keyID, private.PublicKey())
	if err != nil {
		return nil, err
	}
	return &LocalSigner{private: private, public: public}, nil
}

// Public returns the verification key.
func (s *LocalSigner) Public() PublicKey {
	return s.public
}

// SigningKey implements Signer.
func (s *LocalSigner) SigningKey(context.Context) (KeyInfo, error) {
	return KeyInfo{KeyID: s.public.KeyID, Algorithm: s.public.Algorithm}, nil
}

// Sign implements Signer.
func (s *LocalSigner) Sign(_ context.Context, key KeyInfo, message []byte) ([]byte, error) {
	if key.KeyID != s.public.KeyID {
		return nil, fmt.Errorf("key %.120q is not held here: %w", key.KeyID, ErrKey)
	}
	return s.private.Sign(nil, message, crypto.Hash(0))
}

// ExternalMu computes the message representative μ of FIPS 204 (algorithm 2, step 10, and algorithm
// 7, step 6) with the empty context that RFC 9964 prescribes. The key service signs μ, so it never
// sees the message (K18 LLD 4.2); the result is an ordinary ML-DSA signature over the message.
func ExternalMu(key PublicKey, message []byte) ([]byte, error) {
	public, ok := key.key.(*mldsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("external μ needs an ML-DSA key: %w", ErrKey)
	}
	const size = 64
	hash := sha3.NewSHAKE256()
	parts := [][]byte{
		sha3.SumSHAKE256(public.Bytes(), size),
		{0, 0}, // pure ML-DSA, context of length zero
		message,
	}
	for _, part := range parts {
		if _, err := hash.Write(part); err != nil {
			return nil, fmt.Errorf("compute μ: %w", err)
		}
	}
	mu := make([]byte, size)
	if _, err := hash.Read(mu); err != nil {
		return nil, fmt.Errorf("compute μ: %w", err)
	}
	return mu, nil
}
