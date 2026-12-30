// Package sealing seals what people write with the key k18.data (K18 LLD part 2, 3).
package sealing

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// purpose is what the key service calls the key.
const purpose = "k18.data"

// Texts implements switches.Texts.
type Texts struct{ box *keys.Box }

// New returns the texts that a key service seals.
func New(service *keys.Service) *Texts {
	return &Texts{service.Box(purpose)}
}

// Seal implements switches.Texts.
func (t *Texts) Seal(ctx context.Context, text string) (switches.Text, error) {
	hash := wire.SHA256([]byte(text))
	sealed, err := t.box.Seal(ctx, []byte(text), place(hash))
	if err != nil {
		return switches.Text{}, err
	}
	stored, err := json.Marshal(sealed)
	if err != nil {
		return switches.Text{}, fmt.Errorf("encode a sealed text: %w", err)
	}
	return switches.Text{Hash: hash, Sealed: stored}, nil
}

// Open implements switches.Texts.
func (t *Texts) Open(ctx context.Context, text switches.Text) (string, error) {
	if text.Sealed == nil {
		return "", nil
	}
	var sealed keys.Sealed
	if err := json.Unmarshal(text.Sealed, &sealed); err != nil {
		return "", fmt.Errorf("decode a sealed text: %w", err)
	}
	opened, err := t.box.Open(ctx, sealed, place(text.Hash))
	return string(opened), err
}

// place binds a sealed text to its hash. The evidence chain has the same hash, so a text that somebody
// has moved to another change in the database cannot be opened there.
func place(hash wire.Hash) string { return "text/" + string(hash) }
