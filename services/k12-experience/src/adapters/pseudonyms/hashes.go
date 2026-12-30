// Package pseudonyms turns pseudonyms into the keyed hashes of run records (K12 LLD 4). K12 makes the
// keys itself and keeps them sealed under k12.data, because K18 has no operation for keyed hashes.
package pseudonyms

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
)

const (
	keySize = 32
	// renewal is how long a hash key is used before K18 is asked for it again. It is longer than the
	// time for which the key that seals it is held, so K18 is really asked.
	renewal = 5 * time.Minute
	// purpose is what K12 asks K18 for when no run is behind it.
	purpose = "learn"
)

// Box seals values that only K18 can open again; keys.Box does.
type Box interface {
	Seal(ctx context.Context, value []byte, place string) (keys.Sealed, error)
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Store keeps the sealed hash keys; postgres.Store does.
type Store interface {
	// HashKey returns the key of a period, and false when the period has none yet.
	HashKey(ctx context.Context, period people.Period) (keys.Sealed, bool, error)
	// AddHashKey keeps the key of a period that has none yet, and returns the one that counts.
	AddHashKey(ctx context.Context, period people.Period, key keys.Sealed) (keys.Sealed, error)
}

// Hashes makes keyed hashes with the hash keys of the periods in use.
type Hashes struct {
	box   Box
	store Store
	log   *slog.Logger

	mu    sync.Mutex
	known map[people.Period]hashKey
	// unanswered is why K18 did not confirm the keys the last time.
	unanswered error
}

// hashKey is the key of a period as it is stored and as it is used.
type hashKey struct {
	sealed keys.Sealed
	value  []byte
}

// New returns the hashes of the unit.
func New(box Box, store Store, log *slog.Logger) *Hashes {
	return &Hashes{box: box, store: store, log: log, known: map[people.Period]hashKey{}}
}

// Person returns the hash that stands for a person or a service account in a period.
func (h *Hashes) Person(ctx context.Context, period people.Period, person wire.Pseudonym) (people.Hash, error) {
	return h.sum(ctx, period, "person", []byte(person))
}

// Content returns a hash by which the same content is recognised, and from which nobody can guess it.
func (h *Hashes) Content(ctx context.Context, period people.Period, content []byte) ([]byte, error) {
	return h.sum(ctx, period, "content", content)
}

// sum returns the hash of a value of one kind.
func (h *Hashes) sum(ctx context.Context, period people.Period, kind string, value []byte) ([]byte, error) {
	key, err := h.key(ctx, period)
	if err != nil {
		return nil, err
	}
	sum := hmac.New(sha256.New, key)
	sum.Write([]byte(kind + "\n"))
	sum.Write(value)
	return sum.Sum(nil), nil
}

// key returns the hash key of a period. The first use in a period makes it.
func (h *Hashes) key(ctx context.Context, period people.Period) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if key, known := h.known[period]; known {
		return key.value, nil
	}
	sealed, found, err := h.store.HashKey(ctx, period)
	if err == nil && !found {
		sealed, err = h.create(ctx, period)
	}
	if err != nil {
		return nil, err
	}
	value, err := h.box.Open(ctx, sealed, place(period))
	if err != nil {
		return nil, err
	}
	h.known[period] = hashKey{sealed, value}
	return value, nil
}

// create makes the key of a period. Another instance can be faster; then its key counts.
func (h *Hashes) create(ctx context.Context, period people.Period) (keys.Sealed, error) {
	value := make([]byte, keySize)
	if _, err := rand.Read(value); err != nil {
		return keys.Sealed{}, err
	}
	sealed, err := h.box.Seal(ctx, value, place(period))
	if err != nil {
		return keys.Sealed{}, err
	}
	return h.store.AddHashKey(ctx, period, sealed)
}

// Run renews the keys as long as the unit runs.
func (h *Hashes) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(renewal):
			h.Renew(ctx)
		}
	}
}

// Renew asks K18 for every key again. A key that K18 refuses is not used any more. While K18 does not
// answer, the unit goes on with the keys it has, so that runs are recorded (K12 LLD 5).
func (h *Hashes) Renew(ctx context.Context) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(purpose))
	defer cancel()
	h.mu.Lock()
	held := maps.Clone(h.known)
	h.mu.Unlock()
	var unanswered error
	for period, key := range held {
		_, err := h.box.Open(ctx, key.sealed, place(period))
		if err == nil {
			continue
		}
		if found, known := problem.As(err); known && found.Class == problem.Halted {
			unanswered = err
			continue
		}
		h.log.Error("hash key dropped", "area", string(period.Area), "error", err)
		h.mu.Lock()
		delete(h.known, period)
		h.mu.Unlock()
	}
	h.mu.Lock()
	h.unanswered = unanswered
	h.mu.Unlock()
}

// Confirmed returns an error while K18 does not answer for the keys in use.
func (h *Hashes) Confirmed() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.unanswered
}

// place binds a sealed key to its period.
func place(period people.Period) string {
	return fmt.Sprintf("hash_key/%s/%d", period.Area, period.Year)
}
