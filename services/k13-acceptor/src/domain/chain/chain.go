// Package chain is the only writer of the evidence chain (K13 LLD 3). It gives every entry its place,
// records it in the index and appends it to the log, and confirms it when both hold it durably. An
// entry that is not confirmed did not happen for its writer: nothing is kept here to be written later.
// Readers work beside the writer (read.go).
package chain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

const (
	// roundSize ends the collection of submissions for one round; the last one may exceed it.
	roundSize = 500
	// stepLimit bounds the time of a round and of every other step of the writer. The callers of a
	// round have given up long before (K13 LLD 3.2).
	stepLimit = 10 * time.Second
	// probePause is the time without entries after which index and log have to show that they can still
	// be written, retryPause the time between two attempts to go on after a halt.
	probePause = 5 * time.Second
	retryPause = time.Second
)

// ErrConflict is returned when an idempotency key was used before with different content.
var ErrConflict = errors.New("the idempotency key was used before with different content")

// Reason says what is wrong when the chain takes no entries.
type Reason string

// The reasons; each is the reason of a code halted.<reason> and of the event k13.halted.
const (
	Log         Reason = "log"
	Consistency Reason = "consistency"
)

// Halt is the error of a chain that takes no entries.
type Halt struct {
	Reason Reason
	Cause  error
}

// Error implements error.
func (h *Halt) Error() string {
	return fmt.Sprintf("no entries are taken (%s): %v", h.Reason, h.Cause)
}

// Unwrap returns the cause.
func (h *Halt) Unwrap() error {
	return h.Cause
}

// haltFor returns the halt for a failure. What is no contradiction is a store that does not work.
func haltFor(err error) *Halt {
	if errors.Is(err, ErrContradiction) {
		return &Halt{Consistency, err}
	}
	return &Halt{Log, err}
}

// Head is the state of the tree: the number of entries and the leaf of the last one.
type Head struct {
	Size uint64
	Leaf wire.Hash
}

// Place is where an entry stands.
type Place struct {
	Sequence uint64
	Leaf     wire.Hash
	Time     wire.Timestamp
}

// Chain takes entries one round after the other.
type Chain struct {
	index Index
	tree  Tree
	log   *slog.Logger
	queue chan *submission
	// doubts takes what readers find wrong with log or index.
	doubts chan error
	// suspect repeats the check that found a contradiction, or is nil. Only the writer uses it.
	suspect check

	mu   sync.RWMutex
	head Head
	// halt is why no entries are taken, or nil, since is when that began; stopped is closed when it
	// begins.
	halt    *Halt
	since   time.Time
	stopped chan struct{}
}

// submission is what one caller waits for: entries that are taken together or not at all.
type submission struct {
	// ctx tells the writer whether the caller still waits.
	ctx    context.Context
	drafts []intake.Draft
	result chan result
}

// result is the answer to a submission.
type result struct {
	places []Place
	err    error
}

// New returns a chain that takes nothing until Run has brought index and log together.
func New(index Index, tree Tree, log *slog.Logger) *Chain {
	return &Chain{
		index: index, tree: tree, log: log, queue: make(chan *submission), doubts: make(chan error, 1),
		halt: &Halt{Log, errors.New("the log is being opened")}, since: time.Now(),
	}
}

// Head returns the state of the tree after the last confirmed entry.
func (c *Chain) Head() Head {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.head
}

// Halted returns the halt that keeps the chain from taking entries, with the time since when none is
// taken, or nil.
func (c *Chain) Halted() (*Halt, time.Time) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.halt, c.since
}

// Ready returns nil, or the halt that keeps the chain from taking entries.
func (c *Chain) Ready() error {
	_, err := c.open()
	return err
}

// open returns a channel that is closed as soon as the chain stops taking entries, or the halt.
func (c *Chain) open() (<-chan struct{}, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.halt != nil {
		return nil, c.halt
	}
	return c.stopped, nil
}

// Write adds entries, all or none, and returns their places in the same order. It returns only after
// they are durable; an entry whose key was used before for the same content keeps its first place.
// The error is ErrConflict, a *Halt, or that of the context. After the last two an entry may have got
// its place nevertheless; the caller finds out by writing it again with the same key.
func (c *Chain) Write(ctx context.Context, drafts []intake.Draft) ([]Place, error) {
	waiting := &submission{ctx, drafts, make(chan result, 1)}
	for {
		stopped, err := c.open()
		if err != nil {
			return nil, err
		}
		select {
		case c.queue <- waiting:
			select {
			case answer := <-waiting.result:
				return answer.places, answer.err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case <-stopped:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Run writes until the context ends. After every failure it compares index and log before it takes
// anything again, because it cannot know how far the failed round came.
func (c *Chain) Run(ctx context.Context) error {
	for {
		head, err := c.align(ctx)
		if err == nil {
			err = c.probe(ctx)
		}
		if err == nil {
			c.resume(head)
			err = c.serve(ctx)
		}
		if ctx.Err() != nil {
			c.stop(&Halt{Log, errors.New("the unit ends")})
			return nil
		}
		// The comparison after a failure looks at the last entries only. It must not let the chain go on
		// while something further back is wrong.
		if found, isDoubt := errors.AsType[*doubt](err); isDoubt {
			c.suspect = found.again
		}
		if halt := haltFor(err); c.stop(halt) {
			c.log.Error("no entries are taken", "reason", string(halt.Reason), "error", halt.Cause)
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryPause):
		}
	}
}

// serve runs rounds until one fails or the context ends.
func (c *Chain) serve(ctx context.Context) error {
	idle := time.NewTicker(probePause)
	defer idle.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-idle.C:
			if err := c.probe(ctx); err != nil {
				return err
			}
		case err := <-c.doubts:
			return err
		case first := <-c.queue:
			if err := c.round(ctx, c.gather(first)); err != nil {
				return err
			}
			idle.Reset(probePause)
		}
	}
}

// gather returns a submission together with those that already wait behind it.
func (c *Chain) gather(first *submission) []*submission {
	round, entries := []*submission{first}, len(first.drafts)
	for entries < roundSize {
		select {
		case next := <-c.queue:
			round, entries = append(round, next), entries+len(next.drafts)
		default:
			return round
		}
	}
	return round
}

// probe finds out whether index and log can be written when nobody writes, so that the unit does not
// report a state that nobody has tried.
func (c *Chain) probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	return errors.Join(c.index.Probe(ctx), c.tree.Probe(ctx))
}

// resume lets entries in from a state in which index and log agree.
func (c *Chain) resume(head Head) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.head, c.halt, c.stopped = head, nil, make(chan struct{})
	c.log.Info("entries are taken", "size", head.Size)
}

// stop keeps entries out and reports whether the halt says anything new.
func (c *Chain) stop(halt *Halt) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.halt
	if before == nil {
		close(c.stopped)
		c.since = time.Now()
	}
	c.halt = halt
	return before == nil || before.Error() != halt.Error()
}
