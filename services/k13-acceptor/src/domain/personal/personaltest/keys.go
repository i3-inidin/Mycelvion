// Package personaltest plays K18 in memory, for tests in which time does not pass by itself and nothing
// can go over a network.
package personaltest

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
)

// Keys implements personal.Keys.
type Keys struct {
	mu      sync.Mutex
	delay   time.Duration
	failure error
	// rings are those for which a key was asked, in order.
	rings []string
	made  map[string]dataKey
}

// dataKey is a data key with what it belongs to.
type dataKey struct {
	ring, binding string
	aead          cipher.AEAD
}

// New returns a key service that answers at once.
func New() *Keys {
	return &Keys{made: map[string]dataKey{}}
}

// Answer sets how long every answer takes from now on, and the error it is; nil means keys.
func (k *Keys) Answer(after time.Duration, failure error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.delay, k.failure = after, failure
}

// Rings returns the rings for which a key was asked, in order.
func (k *Keys) Rings() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.rings)
}

// wait lets the time of an answer pass and returns its error.
func (k *Keys) wait(ctx context.Context) error {
	k.mu.Lock()
	delay, failure := k.delay, k.failure
	k.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return failure
	}
}

// New implements personal.Keys.
func (k *Keys) New(ctx context.Context, ring keys.Ring, _ wire.Area, binding string) (personal.Key, error) {
	if err := k.wait(ctx); err != nil {
		return personal.Key{}, err
	}
	secret := make([]byte, 32)
	_, errRandom := rand.Read(secret)
	block, errBlock := aes.NewCipher(secret)
	if err := errors.Join(errRandom, errBlock); err != nil {
		return personal.Key{}, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return personal.Key{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	made, name := dataKey{ring.ID(), binding, aead}, rand.Text()
	k.rings, k.made[name] = append(k.rings, ring.ID()), made
	purpose, holder, _ := strings.Cut(ring.ID(), "/")
	wrapper := wire.KeyRef(purpose + "/" + strings.ReplaceAll(holder, "/", "-") + "@1")
	return personal.Key{Cipher: made, Wrapper: wrapper, Wrapped: []byte(name)}, nil
}

// Open implements personal.Keys.
func (k *Keys) Open(ctx context.Context, part entry.PersonalPart, binding string) (personal.Cipher, error) {
	if err := k.wait(ctx); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	found, known := k.made[string(part.WrappedKey)]
	if !known || found.ring != part.Ring || found.binding != binding {
		return nil, errors.New("the wrapped key does not open")
	}
	return found, nil
}

// Seal implements personal.Cipher.
func (d dataKey) Seal(data []byte, place string) ([]byte, error) {
	return d.aead.Seal(nil, nil, data, []byte(place)), nil //nolint:gosec // this cipher makes its own random nonce
}

// Open implements personal.Cipher.
func (d dataKey) Open(sealed []byte, place string) ([]byte, error) {
	return d.aead.Open(nil, nil, sealed, []byte(place))
}
