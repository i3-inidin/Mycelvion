// Package sealing seals credentials and what people write about them with the key k18.secret (K18 LLD
// part 3, 2).
package sealing

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// purpose is what the key service calls the key.
const purpose = "k18.secret"

// Seals implements secrets.Seals.
type Seals struct{ box *keys.Box }

// New returns the seals that a key service makes.
func New(service *keys.Service) *Seals {
	return &Seals{service.Box(purpose)}
}

// SealValue implements secrets.Seals.
func (s *Seals) SealValue(
	ctx context.Context, secret secrets.Secret, number int, value string,
) ([]byte, error) {
	return s.seal(ctx, value, valuePlace(secret, number))
}

// OpenValue implements secrets.Seals.
func (s *Seals) OpenValue(
	ctx context.Context, secret secrets.Secret, number int, sealed []byte,
) (string, error) {
	return s.open(ctx, sealed, valuePlace(secret, number))
}

// SealText implements secrets.Seals.
func (s *Seals) SealText(ctx context.Context, text string) (secrets.Text, error) {
	hash := wire.SHA256([]byte(text))
	sealed, err := s.seal(ctx, text, textPlace(hash))
	if err != nil {
		return secrets.Text{}, err
	}
	return secrets.Text{Hash: hash, Sealed: sealed}, nil
}

// OpenText implements secrets.Seals.
func (s *Seals) OpenText(ctx context.Context, text secrets.Text) (string, error) {
	if text.Sealed == nil {
		return "", nil
	}
	return s.open(ctx, text.Sealed, textPlace(text.Hash))
}

// seal returns a text in the form in which it is stored.
func (s *Seals) seal(ctx context.Context, text, place string) ([]byte, error) {
	sealed, err := s.box.Seal(ctx, []byte(text), place)
	if err != nil {
		return nil, err
	}
	stored, err := json.Marshal(sealed)
	if err != nil {
		return nil, fmt.Errorf("encode what is sealed: %w", err)
	}
	return stored, nil
}

// open returns what is sealed.
func (s *Seals) open(ctx context.Context, stored []byte, place string) (string, error) {
	var sealed keys.Sealed
	if err := json.Unmarshal(stored, &sealed); err != nil {
		return "", fmt.Errorf("decode what is sealed: %w", err)
	}
	opened, err := s.box.Open(ctx, sealed, place)
	return string(opened), err
}

// valuePlace binds a value to its version, so that one that somebody has moved in the database cannot be
// opened as another credential, or by another holder.
func valuePlace(secret secrets.Secret, number int) string {
	return fmt.Sprintf("%s/%d", secret.ID(), number)
}

// textPlace binds a text to its hash, which the evidence chain has as well.
func textPlace(hash wire.Hash) string { return "reason/" + string(hash) }
