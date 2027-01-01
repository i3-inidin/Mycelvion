// Package lost ends what a component has begun and never ended. The evidence chain has the entry about the
// beginning, but none about the end, because an instance has died or K13 did not answer. Examples are the questions
// of K05 and the calls to models of K10.
package lost

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// least is how much time has to be new for a look into the chain. Otherwise another instance has just looked.
	least = 3 * time.Minute
	// tolerance is how far the clock of the database may go back without a word. Two instances can also get their
	// times in another order than they use them.
	tolerance = time.Minute
	// again is how much is read again after a clock has gone back.
	again = 24 * time.Hour
)

// ErrClock means that the clock of the database has gone back. What has begun since can have an earlier time than
// what was settled before, so the next round reads the last day again.
var ErrClock = errors.New("the clock of the database has gone back, so the last day is read again")

// Beginning is an entry that needs an end. Fields has what the component needs to write that.
type Beginning[T any] struct {
	// Place is the reference to the entry. The end names it, and it is also the key of the end.
	Place   string
	Run     wire.ID
	Written time.Time
	Fields  T
}

// Store remembers until when everything has its end.
type Store interface {
	// Settled also returns the time by the clock of the database, which is the same for all instances.
	Settled(ctx context.Context) (until, now time.Time, err error)
	// Settle never goes back to an earlier time.
	Settle(ctx context.Context, until time.Time) error
	// Reset goes back to a time, and never to a later one.
	Reset(ctx context.Context, until time.Time) error
}

// Chain is the evidence chain in its current epoch. Before a loss of the chain an end can be what was lost.
type Chain[T any] interface {
	// Read gives begun every beginning since a time, and ended every other entry with the place that it names, if
	// any. An end may not be missed because it is written during the reading, so the ends are read last or together
	// with the beginnings, up to the end of the chain. The result is the time of the newest entry up to which no
	// beginning can be missing, or none if there was no entry.
	Read(
		ctx context.Context, since time.Time, begun func(Beginning[T]), ended func(place string),
	) (newest time.Time, err error)
	// Close writes the end of something that is lost, on the account of the component and with the place as its
	// key. When several instances write the same, there is one entry.
	Close(ctx context.Context, beginning Beginning[T]) error
}

// Found is what a round has found.
type Found[T any] struct {
	// Closed has got its end now. Two instances can both say this about the same beginning.
	Closed []Beginning[T]
	// Taken had another end that the reading did not show: it came later, or its time is before the one from
	// which on the chain was read. A finder says it once.
	Taken []Beginning[T]
}

// Finder finds what is lost.
type Finder[T any] struct {
	store    Store
	chain    Chain[T]
	patience time.Duration
	// taken has the places of those that the last round found taken.
	taken map[string]bool

	mu    sync.Mutex
	fault error
}

// New returns a finder. The patience is how old a beginning without an end has to be. It has to be longer than any
// instance can work on it, with a margin for the difference between the clocks of K13 and of the database.
func New[T any](store Store, chain Chain[T], patience time.Duration) *Finder[T] {
	return &Finder[T]{store: store, chain: chain, patience: patience}
}

// Pause is the time between two rounds. It is only half the patience: after the clock has gone back, a round has to
// come before the clock has reached the settled time and the patience, or it cannot see that any more.
func (f *Finder[T]) Pause() time.Duration { return f.patience / 2 }

// Round ends everything that is lost. It returns what it has found also with an error. A finder does one round at a
// time.
func (f *Finder[T]) Round(ctx context.Context) (Found[T], error) {
	found, err := f.round(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fault = err
	return found, err
}

// Fault returns why the last round has not ended everything that is lost, or nil.
func (f *Finder[T]) Fault() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fault
}

// round is Round without its note. An end that cannot be written does not keep the others from theirs. What is
// settled is never later than the patience before the round, and never beyond what was read. So a settled time that
// is later than the patience allows now shows that the clock has gone back.
func (f *Finder[T]) round(ctx context.Context) (found Found[T], err error) {
	since, now, err := f.store.Settled(ctx)
	if err != nil {
		return found, err
	}
	until := now.Add(-f.patience)
	if since.After(until.Add(tolerance)) {
		return found, errors.Join(
			fmt.Errorf("%w: settled was %s", ErrClock, since.UTC().Format(time.RFC3339)),
			f.store.Reset(ctx, now.Add(-again)),
		)
	}
	if until.Before(since.Add(least)) {
		return found, nil
	}
	open, newest, err := f.open(ctx, since, until)
	if err != nil {
		return found, err
	}
	if err := f.close(ctx, open, &found); err != nil || newest.IsZero() {
		return found, err
	}
	if newest.Before(until) {
		until = newest
	}
	return found, f.store.Settle(ctx, until)
}

// close writes all ends and returns the first error. A key that is taken is none: then there is an end.
func (f *Finder[T]) close(ctx context.Context, open []Beginning[T], found *Found[T]) (first error) {
	before := f.taken
	f.taken = map[string]bool{}
	for _, each := range open {
		if err := ctx.Err(); err != nil {
			return errors.Join(first, err)
		}
		err := f.chain.Close(ctx, each)
		received, _ := client.Received(err)
		switch {
		case err == nil:
			found.Closed = append(found.Closed, each)
		case received != nil && received.HasReason("conflict.idempotency"):
			if f.taken[each.Place] = true; !before[each.Place] {
				found.Taken = append(found.Taken, each)
			}
		case first == nil:
			first = err
		}
	}
	return first
}

// open returns the beginnings from a time that have no end, the oldest first, and up to which time the chain was read.
func (f *Finder[T]) open(ctx context.Context, since, until time.Time) ([]Beginning[T], time.Time, error) {
	begun := map[string]Beginning[T]{}
	newest, err := f.chain.Read(ctx, since, func(beginning Beginning[T]) {
		if beginning.Written.Before(until) {
			begun[beginning.Place] = beginning
		}
	}, func(place string) { delete(begun, place) })
	if err != nil {
		return nil, newest, err
	}
	return slices.SortedFunc(maps.Values(begun), func(a, b Beginning[T]) int {
		return a.Written.Compare(b.Written)
	}), newest, nil
}
