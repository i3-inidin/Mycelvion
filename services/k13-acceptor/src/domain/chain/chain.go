// Package chain is the only writer of the evidence chain (K13 LLD 3). It gives every entry its place,
// records it in the index and appends it to the log, and confirms it when both hold it durably. An
// entry that is not confirmed did not happen for its writer: nothing is kept here to be written later.
// Those who want something written wait outside (write.go), readers and the patrol work beside the writer
// (read.go, patrol.go). After a loss the chain goes on in a new epoch (begin.go, gate.go).
package chain

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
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

// Reason says what is wrong when the chain takes no entries.
type Reason string

// The reasons; each is the reason of a code halted.<reason> and of the event k13.halted. A chain that is
// Unconfirmed takes entries from some components only.
const (
	Log         Reason = "log"
	Consistency Reason = "consistency"
	// CheckpointKey says that nobody knows whether the last checkpoint is genuine.
	CheckpointKey Reason = "checkpoint_key"
	Unconfirmed   Reason = "epoch"
)

// Halt is the error of a chain that takes no entries, or none of the one who asks.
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

// haltFor returns the halt for a failure. What is neither a contradiction nor a doubtful checkpoint is a store that
// does not work.
func haltFor(err error) *Halt {
	switch {
	case errors.Is(err, ErrContradiction):
		return &Halt{Consistency, err}
	case errors.Is(err, ErrUnrecorded):
		return &Halt{CheckpointKey, err}
	default:
		return &Halt{Log, err}
	}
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
	// active is the epoch that takes entries. Only the writer changes it, and holds mu for that.
	active
	// installation is part of the name of every writer.
	installation string

	archive     Archive
	keys        personal.Keys
	checkpoints Checkpoints
	draft       func(kind string, fields any) (intake.Draft, error)
	log         *slog.Logger
	queue       chan *submission
	// doubts takes what readers find wrong with log or index.
	doubts chan error
	// suspect is what was found wrong and has to be right before anything is taken, or nil. noted says that
	// the index remembers it, recalled that the index was asked for that of the process before, identified
	// that the log is the one that was signed last. Only the writer uses them.
	suspect                     *Spot
	noted, recalled, identified bool
	// began is what the first entry of this epoch says about the one before, traced that the epochs before were
	// found. Only the writer uses them.
	began  beginning
	traced bool
	// may is the permission to begin the next epoch, and next is that epoch once its stores are open. Only the
	// writer uses them.
	may  Permission
	next active

	mu   sync.RWMutex
	head Head
	// past has the epochs that have ended, the last one first. It stays the same as long as the epoch does.
	past []confirmed
	// waits says that two people have not confirmed the epoch yet.
	waits bool
	// foreign is the last release that somebody else than K14 has written while the epoch waits, or nil.
	foreign error
	// doubtful are the checkpoints by a locked key that K18 does not confirm and that the epoch has begun after.
	doubtful []Signed
	// halt is why no entries are taken, or nil, since is when that began; stopped is closed when it
	// begins.
	halt    *Halt
	since   time.Time
	stopped chan struct{}
	// fault is what keeps the patrol from going on, or nil.
	fault error
}

// New returns the chain that takes entries for the epoch with a number, and may begin the next one if that is
// permitted. It takes nothing until Run has compared the log with the last checkpoint and brought index and log
// together.
func New(number uint64, with Ports, may Permission, log *slog.Logger) *Chain {
	return &Chain{
		active: active{epoch{number, with.Index, with.Tree}, with.Tree}, waits: number > first, may: may,
		installation: with.Installation, archive: with.Archive, keys: with.Keys, checkpoints: with.Checkpoints,
		draft: with.Draft, log: log,
		queue: make(chan *submission), doubts: make(chan error, 1),
		halt: &Halt{Log, errors.New("the log is being opened")}, since: time.Now(),
	}
}

// nameOf returns the whole name of a unit of this installation, as entries have it as their source.
func (c *Chain) nameOf(workload string) string {
	return identity.Name{Installation: c.installation, Component: workload}.String()
}

// Head returns the state of the tree after the last confirmed entry.
func (c *Chain) Head() Head {
	_, head := c.Position()
	return head
}

// Position returns the epoch that takes entries and the state of its tree.
func (c *Chain) Position() (uint64, Head) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.number, c.head
}

// Halted returns the halt that keeps the chain from taking entries, with the time since when that is so, or nil.
// A chain whose epoch nobody has confirmed is halted for the platform, although some may write.
func (c *Chain) Halted() (*Halt, time.Time) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.halt == nil && c.waits {
		return c.unconfirmed(), c.since
	}
	return c.halt, c.since
}

// Ready returns nil, or the halt that keeps the chain from taking entries of anybody.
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

// Run writes until the context ends. After every failure it compares index and log before it takes
// anything again, because it cannot know how far the failed round came.
func (c *Chain) Run(ctx context.Context) error {
	for {
		head, err := c.enter(ctx)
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
		c.suspected(err)
		if halt := haltFor(err); c.stop(halt) {
			c.log.Error("no entries are taken", "reason", string(halt.Reason), "error", halt.Cause)
			if err := c.note(ctx); err != nil {
				c.log.Warn("a restart would forget what is wrong", "error", err)
			}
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
	c.log.Info("entries are taken", "entries", head.Size)
	if c.waits {
		c.log.Warn("two people have to confirm the epoch; until then only those may write whom they need for that")
	}
	if c.may.Epoch > c.number {
		c.log.Warn("no entries are lost, so the permission for a new epoch changes nothing")
	}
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
