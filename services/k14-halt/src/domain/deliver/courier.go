// Package deliver brings to other components what a change of the halts means for them: entries of the
// evidence chain, events, and revocations at K19 (K14 LLD 3.6 and 3.7). Everything waits in the book,
// which every node has, until its receiver has confirmed it, so nothing is lost with a node. Only the
// leader delivers.
package deliver

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

const (
	// look is the longest time between two looks at the book; by them a node learns that it leads.
	look = time.Second
	// pause is the time until the next attempt when a receiver has not taken something.
	pause = 5 * time.Second
)

// Node is the node of K14 on which a courier runs.
type Node interface {
	// Leads returns the term in which this node leads the others, or zero.
	Leads() uint64
	// Changed returns a channel that is closed with the next change of the book.
	Changed() <-chan struct{}
	// Read gives the book as it is now to a function, which must neither keep nor change it.
	Read(ctx context.Context, read func(book *halts.Book)) error
	// Propose has a command carried out by all nodes.
	Propose(ctx context.Context, command halts.Command) (halts.Outcome, error)
}

// errand is what has to be brought to a receiver next.
type errand struct {
	// waiting is how many there are in all, and since when the oldest of them waits.
	waiting int
	since   time.Time
	// run brings the next one. A repeat has no second effect.
	run func(ctx context.Context) error
	// then is what the book has to do afterwards.
	then halts.Command
}

// Courier delivers one kind of thing, one after the other.
type Courier struct {
	receiver string
	node     Node
	// next returns what the book has for the receiver.
	next func(book *halts.Book) errand
	log  *slog.Logger

	mu sync.Mutex
	// open is the errand that failed last, and fault why.
	open  errand
	fault error
}

// Run delivers until the context ends.
func (c *Courier) Run(ctx context.Context) error {
	for {
		changed, wait := c.node.Changed(), look
		if err := c.deliver(ctx); err != nil {
			changed, wait = nil, pause
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		case <-time.After(wait):
		}
	}
}

// deliver runs the next errand if there is one and this node leads.
func (c *Courier) deliver(ctx context.Context) error {
	var next errand
	if c.node.Leads() != 0 {
		if err := c.node.Read(ctx, func(book *halts.Book) { next = c.next(book) }); err != nil {
			return nil // without a majority nobody knows what waits; the health report says it
		}
	}
	if next.waiting == 0 {
		c.report(next, nil)
		return nil
	}
	err := next.run(ctx)
	if err == nil {
		_, err = c.node.Propose(ctx, next.then)
	}
	c.report(next, err)
	return err
}

// inRun returns the context of a call that K14 makes on its own account because of a change: in the run
// that has brought the change about, and for the same purpose.
func inRun(ctx context.Context, origin halts.Origin) (context.Context, context.CancelFunc) {
	call := callctx.NewCall(origin.Purpose)
	call.Run = origin.Run
	return callctx.With(ctx, call)
}

// report keeps how an errand went, and logs when that is something new.
func (c *Courier) report(open errand, fault error) {
	c.mu.Lock()
	before := c.fault
	c.open, c.fault = open, fault
	c.mu.Unlock()
	switch about := []any{"component", c.receiver, "count", open.waiting}; {
	case open.waiting == 0:
		// Nothing is left, or another node leads now.
	case fault != nil && (before == nil || before.Error() != fault.Error()):
		c.log.Warn("something waits for its receiver", append(about, "error", fault)...)
	case fault == nil && before != nil:
		c.log.Info("the receiver takes what has waited for it", about...)
	}
}

// Waits returns for how long the oldest thing waits that the receiver has not taken, or zero as long as
// everything arrives.
func (c *Courier) Waits() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault == nil {
		return 0
	}
	return time.Since(c.open.since)
}

// Fault says what waits and why, or nothing as long as everything arrives.
func (c *Courier) Fault() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fault == nil {
		return nil
	}
	return fmt.Errorf("%d wait for %s, the oldest for %s: %w",
		c.open.waiting, c.receiver, time.Since(c.open.since).Truncate(time.Second), c.fault)
}
