// Package deletions takes out of kept answers what rests on originals and statements that nobody can cite any
// more: K09 has deleted them, or they are not in force any more (I-09). What rests on something that K09 does not
// know is only held back, because that is no proof of a deletion (K05 LLD 3.4).
package deletions

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

const (
	// batch is how many answers are read at a time.
	batch = 100
	// memory is how long the unit remembers what is gone. It is longer than any answer takes: one that was in
	// work when an original was deleted can still cite it.
	memory = 10 * time.Minute
)

// Reason says why nobody can cite something any more. The values are those of the evidence type
// k05.conversation.
type Reason string

// The reasons.
const (
	// SourceDeleted is a deleted original, or a statement that has ended with one.
	SourceDeleted Reason = "source_deleted"
	// StatementEnded is a statement that is not in force any more, e.g. rejected or replaced.
	StatementEnded Reason = "statement_ended"
)

// Loss is an original or a statement that no kept answer may cite any more.
type Loss struct {
	Source wire.ID
	Reason Reason
}

// Citing is a kept answer that cites something that is gone.
type Citing struct {
	Conversation, Answer wire.ID
	// Gone are the originals and statements in question.
	Gone []Loss
}

// Part is a part of the deletion log of K09.
type Part struct {
	// Gone are the originals, and the statements that became invalid with them.
	Gone []Loss
	// Last is the number of the last deletion in the part, and End that of the last one in the log.
	Last, End int64
}

// Store keeps the answers, and what is gone.
type Store interface {
	// Reached returns the number of the last deletion of K09 that the store knows.
	Reached(ctx context.Context) (int64, error)
	// Learn remembers what is gone, and the number that is reached with it.
	Learn(ctx context.Context, gone []Loss, reached int64) error
	// Citing returns answers that cite something it remembers, in the order of their IDs and after one.
	Citing(ctx context.Context, after wire.ID, most int) ([]Citing, error)
	// Change replaces an answer by what change makes of it, as long as it is there.
	Change(ctx context.Context, which Citing, change func(answers.Answer) (answers.Answer, error)) error
	// Forget forgets what it has learnt before a time.
	Forget(ctx context.Context, before time.Time) error
}

// Log is the deletion log of K09.
type Log interface {
	// After returns the next deletions after a number.
	After(ctx context.Context, number int64) (Part, error)
}

// Chain is the evidence chain (K13).
type Chain interface {
	// ClaimsRemoved writes that claims of a conversation go because of a loss.
	ClaimsRemoved(ctx context.Context, conversation wire.ID, lost Loss, claims int) error
}

// Passing reports whether a failure is not about one answer: something that all of them need does not work now.
type Passing func(err error) bool

// Cleaner follows the deletions of K09.
type Cleaner struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time
	// Restored is called when K09 was restored, so that it can know less than before.
	Restored func()

	store   Store
	log     Log
	chain   Chain
	passing Passing
	// delays are the answers that could not be changed, although everything around them works.
	delays delays

	mu    sync.Mutex
	fault error
}

// New returns a cleaner.
func New(store Store, log Log, chain Chain, passing Passing) *Cleaner {
	return &Cleaner{
		Now: time.Now, Restored: func() {}, store: store, log: log, chain: chain, passing: passing, delays: delays{},
	}
}

// Round learns what K09 has deleted, and takes out what rests on it. What is known already goes also when K09
// does not answer.
func (c *Cleaner) Round(ctx context.Context) error {
	err := c.round(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fault = err
	return err
}

// Fault returns why the last round has not done everything, or nil.
func (c *Cleaner) Fault() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fault
}

// round is Round without its note.
func (c *Cleaner) round(ctx context.Context) error {
	begun := c.Now()
	learnt := c.learn(ctx)
	if err := c.clean(ctx, begun); err != nil {
		return errors.Join(learnt, err)
	}
	return errors.Join(learnt, c.store.Forget(ctx, begun.Add(-memory)))
}

// learn reads the deletion log from where the last round has stopped.
func (c *Cleaner) learn(ctx context.Context) error {
	reached, err := c.store.Reached(ctx)
	if err != nil {
		return err
	}
	for {
		part, err := c.log.After(ctx, reached)
		if err != nil {
			return err
		}
		if part.End < reached {
			// K09 was restored, and its log has become shorter. All of it counts again.
			part = Part{}
			c.Restored()
		} else if len(part.Gone) == 0 {
			return nil
		}
		if err := c.store.Learn(ctx, part.Gone, part.Last); err != nil {
			return err
		}
		reached = part.Last
	}
}

// clean takes out of every answer what rests on something that is gone. One that cannot be changed does not
// hold up the others, and is tried again after a pause of its own. As long as there is one, there is an error.
func (c *Cleaner) clean(ctx context.Context, begun time.Time) error {
	for after := wire.ID(""); ; {
		found, err := c.store.Citing(ctx, after, batch)
		if err != nil {
			return err
		}
		for _, each := range found {
			after = each.Answer
			if c.delays.skip(each.Answer, begun) {
				continue
			}
			err := c.store.Change(ctx, each, c.without(ctx, each))
			if err != nil && c.passing(err) {
				return err
			}
			c.delays.note(Quoting{Conversation: each.Conversation, Answer: each.Answer}, begun, err)
		}
		if len(found) < batch {
			c.delays.forget(begun)
			return c.delays.fault()
		}
	}
}

// without returns the change of one answer. Everything that goes is in the evidence chain before.
func (c *Cleaner) without(ctx context.Context, which Citing) func(answers.Answer) (answers.Answer, error) {
	return func(answer answers.Answer) (answers.Answer, error) {
		for _, gone := range which.Gone {
			left, removed := answer.Without(gone.Source)
			if err := c.chain.ClaimsRemoved(ctx, which.Conversation, gone, removed); err != nil {
				return answer, err
			}
			answer = left
		}
		return answer, nil
	}
}
