// Package vault signs checkpoints with the keys of K18.
package vault

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
)

// purpose is the one of the keys (K18 LLD 3).
const purpose = "k13.checkpoint"

// Vault implements checkpoints.Keys.
type Vault struct {
	jose.DualSigner
	jose.Past

	service *keys.Service
}

// New returns the keys behind K13's access to K18.
func New(service *keys.Service) Vault {
	return Vault{service.DualSigner(purpose), service.Past(purpose), service}
}

// Published implements checkpoints.Keys.
func (v Vault) Published(ctx context.Context, since time.Time) (jose.KeySet, error) {
	if since.IsZero() {
		return v.service.KeySet(ctx, purpose)
	}
	return v.service.KeySetSince(ctx, purpose, since)
}
