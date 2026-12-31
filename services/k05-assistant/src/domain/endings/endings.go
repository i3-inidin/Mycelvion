// Package endings ends conversations, at the wish of the person or after the time of retention. The content
// goes only when no legal hold covers the person, and never without an entry in the evidence chain (K05
// LLD 3.2). After a restore it repeats what the chain says has ended, erasures included.
package endings

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// batch is how many conversations are read or closed at a time.
	batch = 500
	// overlap is how far before the last known ending the chain is read again. It covers clocks that
	// differ, and what was under way when a backup was made.
	overlap = 24 * time.Hour
)

// Reason says why a conversation has ended.
type Reason string

// The reasons that end a conversation (evidence type k05.conversation).
const (
	Person    Reason = "person"
	Retention Reason = "retention"
	Erasure   Reason = "erasure"
)

// Ending is a conversation that has ended for the person, while its content is still there.
type Ending struct {
	Conversation wire.ID
	Person       wire.Pseudonym
	Reason       Reason
	// Questions is how many the conversation had.
	Questions int
	// Recorded says that the evidence chain knows of the ending.
	Recorded bool
}

// Store keeps the conversations.
type Store interface {
	// CloseInactive ends conversations without a question since a time, and returns how many.
	CloseInactive(ctx context.Context, since time.Time, most int) (int, error)
	// Ended returns ended conversations by their IDs, beginning after one.
	Ended(ctx context.Context, after wire.ID, most int) ([]Ending, error)
	// Record notes that the chain knows of an ending.
	Record(ctx context.Context, conversation wire.ID) error
	// Destroy deletes a conversation with its key, and reports whether it was there.
	Destroy(ctx context.Context, conversation wire.ID) (bool, error)
	// Repeat does again what the chain says: it deletes a conversation, or ends one that is open, and reports
	// whether there was one. Known stays as it is, because entries that are older may not be repeated yet.
	Repeat(ctx context.Context, ending Ending, destroyed bool) (bool, error)
	// Known returns the time up to which the store has everything that the chain says about endings.
	Known(ctx context.Context) (time.Time, error)
	// KnowUntil moves this time, and never back.
	KnowUntil(ctx context.Context, until time.Time) error
}

// Holds knows whether a legal hold keeps what the assistant has about a person (K17).
type Holds interface {
	Keep(ctx context.Context, person wire.Pseudonym) (bool, error)
}

// Chain is the evidence chain (K13).
type Chain interface {
	// Closed writes that a conversation has ended and its content has to stay for now.
	Closed(ctx context.Context, ending Ending) error
	// Destroyed writes that the content of a conversation goes now.
	Destroyed(ctx context.Context, ending Ending) error
	// Endings gives take every ending that was written since a time.
	Endings(ctx context.Context, since time.Time, take func(ending Ending, destroyed bool) error) error
}

// Finisher destroys what has ended.
type Finisher struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	store     Store
	holds     Holds
	chain     Chain
	retention time.Duration

	mu      sync.Mutex
	left    int
	reason  error
	missing error
}

// New returns a finisher. Conversations end by themselves when they had no question for the time of
// retention.
func New(store Store, holds Holds, chain Chain, retention time.Duration) *Finisher {
	return &Finisher{
		Now: time.Now, store: store, holds: holds, chain: chain, retention: retention, missing: errNotRead,
	}
}

// Finish destroys the content of an ended conversation and reports whether it is gone. It stays while a
// legal hold covers the person. With an error it stays as well, and a later round tries again.
func (f *Finisher) Finish(ctx context.Context, ending Ending) (bool, error) {
	asking := newInquiry(f.holds)
	gone, err := f.finish(ctx, asking, ending)
	return gone, errors.Join(err, asking.failure)
}

// finish is Finish with an inquiry that several conversations share. A failure of K17 is no error here:
// the inquiry has it, and the ending is recorded all the same.
func (f *Finisher) finish(ctx context.Context, asking *inquiry, ending Ending) (bool, error) {
	if asking.frees(ctx, ending.Person) {
		if err := f.chain.Destroyed(ctx, ending); err != nil {
			return false, err
		}
		_, err := f.store.Destroy(ctx, ending.Conversation)
		return err == nil, err
	}
	// After a restore the next round ends by itself what was too old.
	if ending.Recorded || ending.Reason == Retention {
		return false, nil
	}
	if err := f.chain.Closed(ctx, ending); err != nil {
		return false, err
	}
	return false, f.store.Record(ctx, ending.Conversation)
}

// Round ends the conversations that nobody has used for the time of retention, and tries again to
// destroy everything that has ended.
func (f *Finisher) Round(ctx context.Context) error {
	left, err := f.round(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left, f.reason = left, err
	return err
}

// round returns how many ended conversations it has seen whose content stays.
func (f *Finisher) round(ctx context.Context) (int, error) {
	for closed := batch; closed == batch; {
		var err error
		if closed, err = f.store.CloseInactive(ctx, f.Now().Add(-f.retention), batch); err != nil {
			return 0, err
		}
	}
	asking, left, after := newInquiry(f.holds), 0, wire.ID("")
	for {
		ended, err := f.store.Ended(ctx, after, batch)
		if err != nil {
			return left, err
		}
		for _, each := range ended {
			gone, err := f.finish(ctx, asking, each)
			if err != nil {
				return left + 1, err
			}
			if !gone {
				left++
			}
			after = each.Conversation
		}
		if len(ended) < batch {
			return left, asking.failure
		}
	}
}

// Left returns how many ended conversations still had their content after the last round.
func (f *Finisher) Left() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.left
}

// Fault returns why the last round could not destroy everything, or nil. A legal hold is no fault.
func (f *Finisher) Fault() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reason
}

// errNotRead is the reason until the chain has been read for the first time.
var errNotRead = errors.New("the entries about ended conversations are not read yet")

// Repeat ends again what the chain says has ended, and returns how much of it was there. After a restore
// the database may have conversations again that were destroyed (I-09 by analogy).
func (f *Finisher) Repeat(ctx context.Context) (int, error) {
	repeated, err := f.repeat(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing = err
	return repeated, err
}

// Repeated returns nil as soon as Repeat has succeeded, and until then the reason why it has not. Before
// that nobody may see a conversation, and nothing new may end: what was last known would be lost.
func (f *Finisher) Repeated() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.missing
}

// repeat is Repeat without its note. The store knows what it has repeated only when all of it is done: whoever
// begins again after a failure, and another instance that starts meanwhile, find the same entries.
func (f *Finisher) repeat(ctx context.Context) (int, error) {
	begun := f.Now()
	known, err := f.store.Known(ctx)
	if err != nil {
		return 0, err
	}
	repeated := 0
	err = f.chain.Endings(ctx, known.Add(-overlap), func(ending Ending, destroyed bool) error {
		found, err := f.store.Repeat(ctx, ending, destroyed)
		if found {
			repeated++
		}
		return err
	})
	if err != nil {
		return repeated, err
	}
	return repeated, f.store.KnowUntil(ctx, begun)
}

// inquiry asks K17 once for every person, and not at all any more after it has failed.
type inquiry struct {
	holds   Holds
	covered map[wire.Pseudonym]bool
	failure error
}

// newInquiry returns an inquiry that has not asked yet.
func newInquiry(holds Holds) *inquiry {
	return &inquiry{holds: holds, covered: map[wire.Pseudonym]bool{}}
}

// frees reports whether K17 has said that no legal hold covers a person.
func (i *inquiry) frees(ctx context.Context, person wire.Pseudonym) bool {
	covered, known := i.covered[person]
	if known || i.failure != nil {
		return known && !covered
	}
	covered, err := i.holds.Keep(ctx, person)
	if err != nil {
		i.failure = err
		return false
	}
	i.covered[person] = covered
	return !covered
}
