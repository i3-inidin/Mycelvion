// Package signing turns claims into a signed token (K19 LLD 3.1, step 8).
package signing

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

// Signer implements issuing.Signer.
type Signer struct{ keys jose.Signer }

// New returns a signer of tokens. The keys are those of K18 for tokens.Purpose.
func New(keys jose.Signer) *Signer { return &Signer{keys} }

// Sign implements issuing.Signer.
func (s *Signer) Sign(ctx context.Context, claims []byte) (signed, key string, err error) {
	noted := &chosen{Signer: s.keys}
	signed, err = jose.SignCompact(ctx, noted, jose.Header{Type: tokens.Kind}, claims)
	return signed, noted.key, err
}

// chosen notes which key one signature is made with.
type chosen struct {
	jose.Signer

	key string
}

// SigningKey implements jose.Signer.
func (c *chosen) SigningKey(ctx context.Context) (jose.KeyInfo, error) {
	key, err := c.Signer.SigningKey(ctx)
	c.key = key.KeyID
	return key, err
}
