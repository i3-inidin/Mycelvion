// How a caller waits for its entries. Whatever needs K18 happens here and not in a round, so that nobody
// waits for the keys of somebody else.

package chain

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
)

// ErrConflict is returned when an idempotency key was used before with different content.
var ErrConflict = errors.New("the idempotency key was used before with different content")

// submission is what one caller waits for: entries that are taken together or not at all.
type submission struct {
	// ctx tells the writer whether the caller still waits.
	ctx    context.Context
	drafts []intake.Draft
	// parts holds the personal parts of each draft.
	parts []personal.Parts
	// same has the leaves of the entries of which the caller knows that they say the same about people as its
	// draft.
	same   map[wire.Hash]bool
	result chan result
}

// result is the answer to a submission: places, an error, or a question.
type result struct {
	places []Place
	err    error
	unsure []repeat
}

// repeat is a draft whose key belongs to an entry that says something about people. Without keys nobody
// can tell whether both say the same.
type repeat struct {
	draft  intake.Draft
	stored Placed
}

// Write adds entries, all or none, and returns their places in the same order. It returns only after
// they are durable; an entry whose key was used before for the same content keeps its first place.
// The error is ErrConflict, a *Halt, that of the context, or that of K18 when personal parts need it.
// After a halt or the end of the context an entry may have got its place nevertheless; the caller finds
// out by writing it again with the same key.
func (c *Chain) Write(ctx context.Context, drafts []intake.Draft) ([]Place, error) {
	waiting := &submission{ctx: ctx, drafts: drafts, same: map[wire.Hash]bool{}, result: make(chan result, 1)}
	err, renewed := c.prepare(waiting), false
	for err == nil {
		answer := c.submit(waiting)
		switch {
		case len(answer.unsure) > 0:
			err = c.compare(waiting, answer.unsure)
		case errors.Is(answer.err, personal.ErrOutdated) && !renewed:
			err, renewed = c.prepare(waiting), true
		default:
			return answer.places, answer.err
		}
	}
	return nil, err
}

// prepare gets the keys for the personal parts of a submission. A chain that takes no entries says so
// before.
func (c *Chain) prepare(waiting *submission) error {
	if err := c.Ready(); err != nil {
		return err
	}
	waiting.parts = make([]personal.Parts, len(waiting.drafts))
	for index, draft := range waiting.drafts {
		parts, err := personal.Prepare(waiting.ctx, c.keys, draft)
		if err != nil {
			return err
		}
		waiting.parts[index] = parts
	}
	return nil
}

// submit gives a submission to the writer and returns its answer.
func (c *Chain) submit(waiting *submission) result {
	for {
		stopped, err := c.open()
		if err != nil {
			return result{err: err}
		}
		select {
		case c.queue <- waiting:
			select {
			case answer := <-waiting.result:
				return answer
			case <-waiting.ctx.Done():
				return result{err: waiting.ctx.Err()}
			}
		case <-stopped:
		case <-waiting.ctx.Done():
			return result{err: waiting.ctx.Err()}
		}
	}
}

// compare finds out whether entries say the same about people as the drafts with their keys.
func (c *Chain) compare(waiting *submission, unsure []repeat) error {
	for _, each := range unsure {
		same, err := personal.Same(waiting.ctx, c.keys, each.draft, each.stored.Entry)
		if err != nil {
			return err
		}
		if !same {
			return ErrConflict
		}
		waiting.same[each.stored.Leaf] = true
	}
	return nil
}
