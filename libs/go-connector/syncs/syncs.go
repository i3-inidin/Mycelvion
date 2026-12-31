// Package syncs keeps K09 in step with a source: when a worker looks at it, what it delivers, and what it
// does when something does not work (K09 LLD part 2, 3 and 4). The source is behind an adapter, and K09 behind
// the interface Keeper.
package syncs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Kind is a kind of sync.
type Kind string

// The kinds of k09.connector.v1.
const (
	// Full goes through the whole source.
	Full Kind = "full"
	// Delta goes through what has changed since the last sync.
	Delta Kind = "delta"
	// Rights reads again who may read what K09 has.
	Rights Kind = "rights"
)

// The rights modes of k09.retrieval.v1 that a worker knows.
const (
	takenOver = "taken_over"
	mapped    = "mapped"
	liveOnly  = "live_only"
)

// Source is what K09 says about the source of a worker.
type Source struct {
	ID       wire.ID
	Standard string
	Mode     string
	Stopped  bool
	// Changed is when an administrator last changed it.
	Changed time.Time
}

// State says how far K09 has a source.
type State struct {
	// Token is that of the adapter for the next delta sync, or empty.
	Token string
	// LastFullSync is when the last full sync began that came to its end.
	LastFullSync time.Time
	// CompleteUntil says until when K09 has every change, those of sharing as well.
	CompleteUntil time.Time
	// LeftOut is how many items K09 does not have as the source has them.
	LeftOut int
}

// Held is an item that K09 has.
type Held struct {
	Object  wire.ID
	Name    string
	Version string
}

// Readers say who may read an item.
type Readers struct {
	connector.Rights
	// Taken is when the worker began to read the rights.
	Taken time.Time
	// Stale says that others may read the item now, and that nobody knows yet who.
	Stale bool
}

// Delivery is an item with its content.
type Delivery struct {
	Item connector.Item
	// Readers is nil when an administrator maps them.
	Readers *Readers
	Content []byte
	// Key is the same for every attempt, so that K09 takes the item once.
	Key wire.ID
}

// Keeper is K09. Its errors are K09's own answers, or say that there was none.
type Keeper interface {
	// Own returns the source that names this worker as its connector.
	Own(ctx context.Context) (Source, error)
	State(ctx context.Context, source wire.ID) (State, error)
	SaveState(ctx context.Context, source wire.ID, state State) error
	// Items returns the next items that K09 has after an object, or the first ones. After the last one there
	// are none.
	Items(ctx context.Context, source, after wire.ID) ([]Held, error)

	Deliver(ctx context.Context, source wire.ID, delivery Delivery) error
	// Share replaces the readers of an item and returns the version of the content that K09 has.
	Share(ctx context.Context, source wire.ID, name string, readers Readers) (version string, err error)
	Delete(ctx context.Context, source wire.ID, name string) error
}

// Gate says whether a halt covers a call.
type Gate interface {
	Check(call callctx.Call) *problem.Problem
}

// Settings are what a worker needs.
type Settings struct {
	Adapter connector.Adapter
	// Standard is that of the adapter. A source with another one is not for this worker.
	Standard string
	Keeper   Keeper
	Gate     Gate
	Problems *problem.Catalogue
	Log      *slog.Logger
	// Counted counts items by what became of them.
	Counted telemetry.Counter
	// Interval lies between two syncs, and Complete between two full ones.
	Interval, Complete time.Duration
	// AtATime is how many items are worked on at a time.
	AtATime int
	// Largest is how many bytes the content of an item may have.
	Largest int64
}

// Worker keeps K09 in step with one source.
type Worker struct {
	Settings

	status status
	// asked holds the sync that somebody wants now.
	asked chan Kind
	// setbacks is how many syncs in a row ended early.
	setbacks int

	// mu guards what several items change at a time.
	mu sync.Mutex
	// left holds what K09 does not have as the source has it, by the IDs of the items, and again what the
	// next look tries once more of it.
	left  map[string]left
	again map[string]task
	// before is how many of them there were when the unit started. K09 knows only their number, so it counts
	// until a full sync has gone through all of them again.
	before int
	// begun says that this number is known.
	begun bool
}

// New returns a worker that has not begun yet.
func New(settings Settings) *Worker {
	return &Worker{Settings: settings, asked: make(chan Kind, 1), left: map[string]left{}, again: map[string]task{}}
}
