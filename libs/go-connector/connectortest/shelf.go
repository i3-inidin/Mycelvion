// Package connectortest tests connectors: a stand-in for K09 that keeps its contract, a source in memory, and
// the tests that every connector passes (K09 LLD part 2, 7). It is for tests only.
package connectortest

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/worker"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// patience is how long a test waits for something that a worker does.
const patience = 20 * time.Second

// The operations of k09.ingest.v1 as a Call names them. A change of rights that nobody has read yet is one
// of its own here.
const (
	Own       = "getOwnSource"
	ReadState = "getSyncState"
	SaveState = "putSyncState"
	List      = "listItems"
	Deliver   = "ingestItem"
	Share     = "updateRights"
	Stale     = "updateRights, stale"
	Delete    = "deleteItem"
)

// Call is a request of a worker.
type Call struct {
	Operation string
	// Item is the ID of the item, if it is about one.
	Item string
	// Key is the Idempotency-Key of a delivery.
	Key wire.ID
	At  time.Time
}

// Kept is an item as the shelf has it.
type Kept struct {
	Object wire.ID
	connector.Item
	Content []byte
	// Readers is nil when an administrator maps them.
	Readers *syncs.Readers
}

// Shelf stands in for K09: it keeps what a worker delivers. It is a syncs.Keeper itself, for tests without
// connections.
type Shelf struct {
	mu     sync.Mutex
	source syncs.Source
	state  syncs.State
	items  map[string]Kept
	keys   map[wire.ID]bool
	calls  []Call
	fault  func(Call) string
}

// NewShelf returns K09 with a source for a worker, set up an hour ago, and nothing of it yet.
func NewShelf(standard, mode string) *Shelf {
	return &Shelf{
		source: syncs.Source{
			ID: wire.NewID(), Standard: standard, Mode: mode, Changed: time.Now().Add(-time.Hour),
		},
		items: map[string]Kept{}, keys: map[wire.ID]bool{}, fault: func(Call) string { return "" },
	}
}

// Change changes the source as an administrator does.
func (s *Shelf) Change(change func(source *syncs.Source)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.source)
	s.source.Changed = time.Now()
}

// Fail sets for which reason a call fails, e.g. halted.evidence. An empty one lets it succeed.
func (s *Shelf) Fail(fault func(call Call) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fault = fault
}

// Has returns the items that K09 has, by their IDs.
func (s *Shelf) Has() map[string]Kept {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.items)
}

// Reached returns the state that the worker has stored last.
func (s *Shelf) Reached() syncs.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Calls returns the calls so far for some operations, or all of them.
func (s *Shelf) Calls(operations ...string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.calls), func(call Call) bool {
		return len(operations) > 0 && !slices.Contains(operations, call.Operation)
	})
}

// Await waits until K09 has what a test expects.
func (s *Shelf) Await(t *testing.T, expected string, holds func(items map[string]Kept) bool) {
	t.Helper()
	for end := time.Now().Add(patience); !holds(s.Has()); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("K09 never had %s; it has %v", expected, slices.Sorted(maps.Keys(s.Has())))
		}
	}
}

// Own implements syncs.Keeper.
func (s *Shelf) Own(context.Context) (source syncs.Source, err error) {
	err = s.answer(Call{Operation: Own}, func() string {
		source = s.source
		return ""
	})
	return source, err
}

// State implements syncs.Keeper.
func (s *Shelf) State(context.Context, wire.ID) (state syncs.State, err error) {
	err = s.answer(Call{Operation: ReadState}, func() string {
		state = s.state
		return ""
	})
	return state, err
}

// SaveState implements syncs.Keeper.
func (s *Shelf) SaveState(_ context.Context, _ wire.ID, state syncs.State) error {
	return s.answer(Call{Operation: SaveState}, func() string {
		s.state = state
		return ""
	})
}

// Items implements syncs.Keeper with pages of two items.
func (s *Shelf) Items(_ context.Context, _, after wire.ID) (page []syncs.Held, err error) {
	err = s.answer(Call{Operation: List}, func() string {
		for _, kept := range s.items {
			if kept.Object > after {
				page = append(page, syncs.Held{Object: kept.Object, Name: kept.ID, Version: kept.Version})
			}
		}
		slices.SortFunc(page, func(a, b syncs.Held) int { return cmp.Compare(a.Object, b.Object) })
		page = page[:min(len(page), 2)]
		return ""
	})
	return page, err
}

// Deliver implements syncs.Keeper.
func (s *Shelf) Deliver(_ context.Context, _ wire.ID, delivery syncs.Delivery) error {
	item := delivery.Item
	return s.answer(Call{Operation: Deliver, Item: item.ID, Key: delivery.Key}, func() string {
		if s.source.Stopped {
			return "conflict.source_state"
		}
		if s.keys[delivery.Key] {
			return ""
		}
		kept, known := s.items[item.ID]
		if !known {
			kept.Object = wire.NewID()
		}
		s.keys[delivery.Key] = true
		s.items[item.ID] = Kept{kept.Object, item, delivery.Content, latest(kept.Readers, delivery.Readers)}
		return ""
	})
}

// Share implements syncs.Keeper.
func (s *Shelf) Share(_ context.Context, _ wire.ID, name string, readers syncs.Readers) (version string, err error) {
	operation := Share
	if readers.Stale {
		operation = Stale
	}
	err = s.answer(Call{Operation: operation, Item: name}, func() string {
		kept, known := s.items[name]
		if !known {
			return "invalid.not_found"
		}
		kept.Readers = latest(kept.Readers, &readers)
		s.items[name], version = kept, kept.Version
		return ""
	})
	return version, err
}

// Delete implements syncs.Keeper.
func (s *Shelf) Delete(_ context.Context, _ wire.ID, name string) error {
	return s.answer(Call{Operation: Delete, Item: name}, func() string {
		if _, known := s.items[name]; !known {
			return "invalid.not_found"
		}
		delete(s.items, name)
		return ""
	})
}

// latest returns the readers that apply. Those that were read before the current ones change nothing.
func latest(current, read *syncs.Readers) *syncs.Readers {
	if current != nil && read != nil && read.Taken.Before(current.Taken) {
		return current
	}
	return read
}

// answer remembers a call and carries it out, unless it is to fail. The work returns the reason of a
// refusal.
func (s *Shelf) answer(call Call, work func() string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	call.At = time.Now()
	s.calls = append(s.calls, call)
	reason := s.fault(call)
	if reason == "" {
		reason = work()
	}
	if reason == "" {
		return nil
	}
	return worker.Catalogue.New(reason)
}
