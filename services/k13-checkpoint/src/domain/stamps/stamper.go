// The stamper: when it asks for a time stamp, and what happens when none comes.

package stamps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

const (
	// pause is the time between two looks for a checkpoint without a time stamp. A look that takes longer
	// than limit has failed.
	pause, limit = 5 * time.Second, 30 * time.Second
	// again is how long the stamper waits after a failure.
	again = time.Minute
	// grace is how much longer than the interval a checkpoint may wait before that is a gap: long enough
	// for a second and a third question.
	grace = 2 * again
	// drift is how far the clock of an authority may be from ours without a warning.
	drift = time.Minute
	// purpose is that of the events.
	purpose = "system.checkpoint"
)

// Ports are what a stamper works with.
type Ports struct {
	Register  Register
	Authority Authority
	Publish   checkpoints.Publish
}

// Stamper gets the time stamps of one installation.
type Stamper struct {
	interval time.Duration
	ports    Ports
	log      *slog.Logger

	// next is when it asks again after a failure, and missed is that failure. Only Run uses them.
	next   time.Time
	missed error

	mu    sync.Mutex
	last  Stamp
	gap   *Gap
	fault error
}

// New returns a stamper that asks for a time stamp once in an interval, and at once in an epoch that has
// none.
func New(interval time.Duration, ports Ports, log *slog.Logger) *Stamper {
	return &Stamper{interval: interval, ports: ports, log: log}
}

// Report returns the last time stamp, which is empty if none is known, and the gap that has not ended yet, or
// nil.
func (s *Stamper) Report() (Stamp, *Gap) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.gap
}

// Fault returns why there is no time stamp although one is due, or nil.
func (s *Stamper) Fault() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fault
}

// Run gets time stamps until the context ends.
func (s *Stamper) Run(ctx context.Context) error {
	clock := time.NewTicker(pause)
	defer clock.Stop()
	for {
		s.look(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-clock.C:
		}
	}
}

// look does what is due and keeps how that went.
func (s *Stamper) look(ctx context.Context) {
	call := callctx.NewCall(purpose)
	call.Deadline = time.Now().Add(limit)
	limited, cancel := callctx.With(ctx, call)
	defer cancel()
	err := s.stamp(limited)
	if ctx.Err() != nil {
		return // the unit ends, and that is why the look failed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case err != nil && s.fault == nil:
		s.log.Warn("the last checkpoint gets no time stamp", "error", err)
	case err == nil && s.fault != nil:
		s.log.Info("the last checkpoint has its time stamp")
	}
	s.fault = err
}

// stamp gets a time stamp for the last checkpoint if one is due. It returns why there is none although it
// is due.
func (s *Stamper) stamp(ctx context.Context) error {
	state, err := s.ports.Register.State(ctx)
	if err != nil {
		return err
	}
	s.keep(state.Stamp, state.Gap)
	if state.Since.IsZero() || s.canWait(state) {
		return nil
	}
	if s.missed != nil && time.Now().Before(s.next) {
		return s.missed
	}
	s.next = time.Now().Add(again - pause/2)
	stamp, err := s.ports.Authority.Stamp(ctx, state.Checkpoint.Note)
	if err != nil {
		err = errors.Join(err, s.miss(ctx, state, err))
	} else {
		stamp.Epoch, stamp.Size, stamp.Received = state.Checkpoint.Epoch, state.Checkpoint.Size, wire.Now()
		err = s.add(ctx, state, stamp)
	}
	s.missed = err
	return err
}

// canWait reports whether the last time stamp of this epoch is not old enough for the next one. One that
// seems to lie ahead, because our clock was set back, is.
func (s *Stamper) canWait(state State) bool {
	age := time.Since(state.Stamp.Received.Time)
	return state.Stamp.Epoch == state.Checkpoint.Epoch && age >= 0 && age < s.interval-pause/2
}

// late reports whether a checkpoint waits longer than it may.
func (s *Stamper) late(state State) bool {
	return time.Since(state.Since.Time) > s.interval+grace
}

// miss writes down that a gap has begun, once, when a checkpoint waits too long.
func (s *Stamper) miss(ctx context.Context, state State, why error) error {
	if state.Gap != nil || !s.late(state) {
		return nil
	}
	gap := Gap{From: state.Since, Reason: Offline}
	if errors.Is(why, ErrOutage) {
		gap.Reason = Outage
	}
	if err := s.ports.Register.Begin(ctx, gap, gap.entry()); err != nil {
		return fmt.Errorf("the gap cannot be written down: %w", err)
	}
	return nil
}

// entry returns what the evidence chain gets to know about a gap.
func (g Gap) entry() Entry { return Entry{Type: "system.timestamp.gap", Fields: g} }

// add keeps a time stamp, ends the gap if there was one, and tells the others. A gap that nobody has
// written down is one in which this unit did not run.
func (s *Stamper) add(ctx context.Context, state State, stamp Stamp) error {
	entries := []Entry{{Type: "k13.timestamp", Fields: struct {
		Epoch    uint64    `json:"epoch"`
		Size     uint64    `json:"size"`
		Provider string    `json:"provider"`
		Token    wire.Hash `json:"token_hash"`
	}{stamp.Epoch, stamp.Size, stamp.Provider, wire.SHA256(stamp.Token)}}}
	gap := state.Gap
	if gap == nil && s.late(state) {
		gap = &Gap{From: state.Since, Reason: Offline}
	}
	if gap != nil {
		gap.To = stamp.Received
		entries = append(entries, gap.entry())
	}
	added, err := s.ports.Register.Add(ctx, stamp, entries...)
	if err != nil || !added {
		return err
	}
	s.keep(stamp, nil)
	s.log.Info("time stamp received", "entries", stamp.Size, "provider", stamp.Provider)
	if apart := stamp.Time.Sub(stamp.Received.Time).Abs(); apart > drift {
		s.log.Warn("the clock of the authority is not ours", "provider", stamp.Provider, "ms", apart.Milliseconds())
	}
	err = s.ports.Publish(ctx, "k13.timestamp.received", struct {
		Epoch    uint64         `json:"epoch"`
		Size     uint64         `json:"size"`
		Provider string         `json:"provider"`
		Time     wire.Timestamp `json:"time"`
		Late     bool           `json:"added_later"`
	}{stamp.Epoch, stamp.Size, stamp.Provider, stamp.Time, gap != nil})
	if err != nil {
		s.log.Warn("an event cannot be sent", "kind", "k13.timestamp.received", "error", err)
	}
	return nil
}

// keep remembers the last time stamp and the gap that is open for those who ask.
func (s *Stamper) keep(stamp Stamp, gap *Gap) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last, s.gap = stamp, gap
}
