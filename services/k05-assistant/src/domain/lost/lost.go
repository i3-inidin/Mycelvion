// Package lost ends the questions of instances that have died. The evidence chain knows them: it has the entry of
// such a question, but none of its end (K05 LLD 2.6).
package lost

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Patience is how old a question without an end has to be. No answer takes that long, with the proof of its end.
const Patience = 10 * time.Minute

// Question is a question that the evidence chain knows.
type Question struct {
	// Entry is the reference to its entry, as the end of the question names it.
	Entry string
	Run   wire.ID
	Asked time.Time
}

// Store remembers until when every question has its end.
type Store interface {
	Settled(ctx context.Context) (time.Time, error)
	Settle(ctx context.Context, until time.Time) error
}

// Chain is the evidence chain.
type Chain interface {
	// Questions gives take every question since a time.
	Questions(ctx context.Context, since time.Time, take func(Question)) error
	// Ends gives take the entry of every question whose end was written since a time.
	Ends(ctx context.Context, since time.Time, take func(entry string)) error
	// Lost writes that a question has ended without an answer. A question has one end: when several instances
	// write this one, there is one entry, and there is an error when the question has got another end meanwhile.
	Lost(ctx context.Context, question Question) error
}

// Finder finds lost questions.
type Finder struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	store Store
	chain Chain

	mu    sync.Mutex
	fault error
}

// New returns a finder.
func New(store Store, chain Chain) *Finder { return &Finder{Now: time.Now, store: store, chain: chain} }

// Round ends every question that is lost, and returns how many there were.
func (f *Finder) Round(ctx context.Context) (int, error) {
	ended, err := f.round(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fault = err
	return ended, err
}

// Fault returns why the last round has not ended every lost question, or nil.
func (f *Finder) Fault() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fault
}

// round is Round without its note.
func (f *Finder) round(ctx context.Context) (int, error) {
	since, err := f.store.Settled(ctx)
	if err != nil {
		return 0, err
	}
	until := f.Now().Add(-Patience)
	if !until.After(since) {
		return 0, nil
	}
	open, err := f.open(ctx, since, until)
	if err != nil {
		return 0, err
	}
	for ended, each := range open {
		if err := f.chain.Lost(ctx, each); err != nil {
			return ended, err
		}
	}
	return len(open), f.store.Settle(ctx, until)
}

// open returns the questions of a time that have no end. The ends are read last, so a question never looks open
// because its end came while the chain was read.
func (f *Finder) open(ctx context.Context, since, until time.Time) ([]Question, error) {
	var asked []Question
	err := f.chain.Questions(ctx, since, func(question Question) {
		if question.Asked.Before(until) {
			asked = append(asked, question)
		}
	})
	if err != nil || len(asked) == 0 {
		return nil, err
	}
	ended := map[string]bool{}
	if err := f.chain.Ends(ctx, since, func(entry string) { ended[entry] = true }); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(asked, func(question Question) bool { return ended[question.Entry] }), nil
}
