// The search index: the IDM asks for a person by their user name, which is in the database only in
// sealed form (K02 LLD 6.1).

package names

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// indexPlace binds the key of the index to its use.
const indexPlace = "person/user-name"

// IndexKey keeps the wrapped key of the index. All units use the same one, or they would not find what
// another one has stored.
type IndexKey interface {
	// Load returns the kept key, or an empty one.
	Load(ctx context.Context) (key wire.KeyRef, wrapped []byte, err error)
	// Store keeps a key unless there is one already.
	Store(ctx context.Context, key wire.KeyRef, wrapped []byte) error
}

// index makes the values by which people are found.
type index struct {
	keys   *keys.Service
	stored IndexKey

	mu   sync.Mutex
	open *keys.DataKey
}

// of returns the value for a user name at an issuer. The same name at another issuer has another value,
// so that the index does not say whether two people have the same name.
func (i *index) of(ctx context.Context, issuer, user string) ([]byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	text, place := strings.ToLower(user), indexPlace+"/"+issuer
	if i.open != nil {
		value, err := i.open.Index(text, place)
		if !errors.Is(err, keys.ErrExpired) {
			return value, err
		}
	}
	key, err := i.unwrap(ctx)
	if err != nil {
		return nil, err
	}
	i.open = key
	return key.Index(text, place)
}

// unwrap returns the key of the index and makes it with the first use.
func (i *index) unwrap(ctx context.Context) (*keys.DataKey, error) {
	key, wrapped, err := i.stored.Load(ctx)
	if err != nil {
		return nil, err
	}
	if key == "" {
		made, err := i.keys.NewDataKey(ctx, purpose, "", indexPlace)
		if err != nil {
			return nil, err
		}
		if err := i.stored.Store(ctx, made.Key, made.Wrapped); err != nil {
			return nil, err
		}
		// Another unit may have been faster; then its key counts.
		if key, wrapped, err = i.stored.Load(ctx); err != nil {
			return nil, err
		}
	}
	return i.keys.OpenDataKey(ctx, key, wrapped, indexPlace)
}
