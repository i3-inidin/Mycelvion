// Box seals single values, such as the names of people in a table, without a call to K18 for each
// one: a data key is used for up to five minutes and then replaced.

package keys

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxOpened bounds the unwrapped data keys a box remembers.
const maxOpened = 1024

// Sealed is a value as it is stored, with the wrapped key that opens it.
type Sealed struct {
	Key     wire.KeyRef `json:"key"`
	Wrapped []byte      `json:"wrapped"`
	Data    []byte      `json:"data"`
}

// Box seals and opens the values of one purpose, e.g. k02.data.
type Box struct {
	service *Service
	purpose string

	mu      sync.Mutex
	current *DataKey
	opened  map[string]*DataKey
}

// Box returns a box for a purpose.
func (s *Service) Box(purpose string) *Box {
	return &Box{service: s, purpose: purpose, opened: map[string]*DataKey{}}
}

// Seal encrypts a value for a place, e.g. person/<id>/name.
func (b *Box) Seal(ctx context.Context, value []byte, place string) (Sealed, error) {
	key, err := b.sealing(ctx)
	if err != nil {
		return Sealed{}, err
	}
	data, err := key.Seal(value, place)
	if err != nil {
		return Sealed{}, b.service.defect(err)
	}
	return Sealed{Key: key.Key, Wrapped: key.Wrapped, Data: data}, nil
}

// Open decrypts a value from the same place. Data that was changed or moved gives ErrSealed inside
// the error.
func (b *Box) Open(ctx context.Context, sealed Sealed, place string) ([]byte, error) {
	key, err := b.opening(ctx, sealed)
	if err != nil {
		return nil, err
	}
	value, err := key.Open(sealed.Data, place)
	if err != nil {
		return nil, b.service.defect(err)
	}
	return value, nil
}

// sealing returns the data key for new values.
func (b *Box) sealing(ctx context.Context) (*DataKey, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.current != nil && b.current.usable() {
		return b.current, nil
	}
	key, err := b.service.NewDataKey(ctx, b.purpose, "", b.purpose)
	if err != nil {
		return nil, err
	}
	b.current = key
	b.remember(key)
	return key, nil
}

// opening returns the data key a value was sealed with.
func (b *Box) opening(ctx context.Context, sealed Sealed) (*DataKey, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if key, known := b.opened[string(sealed.Wrapped)]; known && key.usable() {
		return key, nil
	}
	key, err := b.service.OpenDataKey(ctx, sealed.Key, sealed.Wrapped, b.purpose)
	if err != nil {
		return nil, err
	}
	b.remember(key)
	return key, nil
}

// remember keeps an unwrapped key and forgets those that may not be held any longer. A full box
// forgets everything, because it can always ask K18 again. The caller holds the lock.
func (b *Box) remember(key *DataKey) {
	for name, other := range b.opened {
		if !other.usable() {
			delete(b.opened, name)
		}
	}
	if len(b.opened) >= maxOpened {
		clear(b.opened)
	}
	b.opened[string(key.Wrapped)] = key
}

// usable reports whether the key can be held long enough for one more use.
func (k *DataKey) usable() bool {
	return time.Until(k.until) > 10*time.Second
}
