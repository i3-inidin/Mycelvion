// Package vault gets the keys of personal parts from K18 (K13 LLD 2.3).
package vault

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
)

// Vault implements personal.Keys. Every error of its methods is a problem of the catalogue of K13.
type Vault struct {
	service *keys.Service
}

// New returns the vault behind K13's access to K18.
func New(service *keys.Service) Vault {
	return Vault{service}
}

// New implements personal.Keys. Only K18 knows which rings exist, so K13 asks for the key first and
// creates the ring when there is none. The ring of a person belongs to no area, because a person can
// have several (contract k18.key-service.v1).
func (v Vault) New(ctx context.Context, ring keys.Ring, _ wire.Area, binding string) (personal.Key, error) {
	made, err := v.service.NewDataKey(ctx, ring.Purpose, ring.ID(), binding)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		if err := v.service.CreateRing(ctx, ring); err != nil {
			return personal.Key{}, err
		}
		made, err = v.service.NewDataKey(ctx, ring.Purpose, ring.ID(), binding)
	}
	if err != nil {
		return personal.Key{}, err
	}
	return personal.Key{Cipher: made, Wrapper: made.Key, Wrapped: made.Wrapped}, nil
}

// Open implements personal.Keys.
func (v Vault) Open(ctx context.Context, part entry.PersonalPart, binding string) (personal.Cipher, error) {
	opened, err := v.service.OpenDataKey(ctx, part.Key, part.WrappedKey, binding)
	if err != nil {
		return nil, err // not opened itself: a nil key inside an interface is not nil
	}
	return opened, nil
}
