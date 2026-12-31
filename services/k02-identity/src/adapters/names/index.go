// The search index: the IDM asks for a person by their user name, which is in the database only in
// sealed form (K02 LLD 6.1). Its key also makes the fingerprints of names.

package names

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// indexPlace binds the key of the index to its use.
const indexPlace = "person/user-name"

// pause is how long K18 is not asked again for the key of the index after it has said that the key is halted. A
// comparison with a listing needs this key for everybody in it, and would otherwise ask as many times.
const pause = time.Second

// IndexKey keeps the wrapped key of the index. All units use the same one, or they would not find what
// another one has stored.
type IndexKey interface {
	// Load returns the kept key, or an empty one.
	Load(ctx context.Context) (key wire.KeyRef, wrapped []byte, err error)
	// Store keeps a key unless there is one already.
	Store(ctx context.Context, key wire.KeyRef, wrapped []byte) error
}

// index makes values that say no more about a text than whether it is the same.
type index struct {
	keys   *keys.Service
	stored IndexKey

	mu   sync.Mutex
	open *keys.DataKey
	// refused says that the key was halted at the time asked.
	refused error
	asked   time.Time
}

// of returns the value of a text at a place. The same text at another place has another value.
func (i *index) of(ctx context.Context, text, place string) ([]byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.open != nil {
		value, err := i.open.Index(text, place)
		if !errors.Is(err, keys.ErrExpired) {
			return value, err
		}
	}
	if i.refused != nil && time.Since(i.asked) < pause {
		return nil, i.refused
	}
	i.refused = nil
	key, err := i.unwrap(ctx)
	if err = halted(err); errors.Is(err, directory.ErrNamesHalted) {
		i.refused, i.asked = err, time.Now()
	}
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
