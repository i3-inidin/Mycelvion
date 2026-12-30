// Package watch halts the installation when a part of the trust kernel gives no sign of life any more,
// and lets that halt end when the part is back (K14 LLD 3.5). It also brings halts back from their
// observation when K15 finds something (3.4).
package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The times of a watcher (K14 LLD 3.5).
const (
	// look is the time between two looks at what is known.
	look = time.Second
	// quiet is how long no heartbeat may come before K14 asks the component itself. A component that
	// has said that it is halted has to say so again within that time.
	quiet = 10 * time.Second
	// askEvery is the time between two questions, and askTime how long an answer may take.
	askEvery = 5 * time.Second
	askTime  = 2 * time.Second
)

// Node is the node of K14 on which a watcher runs.
type Node interface {
	// Leads returns the term in which this node leads the others, or zero.
	Leads() uint64
	// Read gives the book as it is now to a function, which must neither keep nor change it.
	Read(ctx context.Context, read func(book *halts.Book)) error
	// Propose has a command carried out by all nodes.
	Propose(ctx context.Context, command halts.Command) (halts.Outcome, error)
}

// Watcher watches one component. Every node hears the heartbeats, but only the leader asks, halts and
// lets a halt end.
type Watcher struct {
	component Component
	node      Node
	// minutes is the length of the observation when the component is back.
	minutes int
	log     *slog.Logger

	mu sync.Mutex
	// term is the one in which this node leads, and began when that began. Nobody has asked the
	// component for this node before.
	term  uint64
	began time.Time
	// beat is the time of the last heartbeat, or of the start.
	beat time.Time
	// said is the time of the last word of the component, and ready what it said. alive is the last
	// time at which it was ready.
	said, alive time.Time
	ready       bool
	// asked is the time of the last question, as long as the component has to be asked, and fault why
	// its answer was no sign of life.
	asked time.Time
	fault error
}

// New returns a watcher; Run has to follow.
func New(component Component, node Node, minutes int, log *slog.Logger) *Watcher {
	return &Watcher{component: component, node: node, minutes: minutes, log: log, beat: time.Now()}
}

// Heartbeat takes over what the component has sent by itself. It counts for the time at which it was
// sent, however long it was on its way.
func (w *Watcher) Heartbeat(ready bool, sent time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := time.Now(); sent.After(now) {
		sent = now
	}
	if sent.After(w.beat) {
		w.beat = sent
	}
	w.learn(ready, sent)
}

// learn takes over a word of the component unless a newer one is known.
func (w *Watcher) learn(ready bool, at time.Time) {
	if at.Before(w.said) {
		return
	}
	w.said, w.ready = at, ready
	if ready {
		w.alive = at
	}
}

// Run watches until the context ends.
func (w *Watcher) Run(ctx context.Context) error {
	clock := time.NewTicker(look)
	defer clock.Stop()
	for {
		w.look(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-clock.C:
		}
	}
}

// look asks the component if that is due, and changes its halt if what is known says so.
func (w *Watcher) look(ctx context.Context) {
	if !w.leads(w.node.Leads()) {
		return
	}
	if w.due() {
		w.ask(ctx)
	}
	missing, back := w.verdict()
	if !missing && !back {
		return
	}
	var phase halts.Phase
	if err := w.node.Read(ctx, func(book *halts.Book) { phase = book.Signalled(w.component.reason) }); err != nil {
		return // without a majority nobody orders anything; the health report says it
	}
	if (missing && phase != halts.Active) || (back && phase == halts.Active) {
		w.signal(ctx, missing)
	}
}

// leads takes over whether this node leads, and since when.
func (w *Watcher) leads(term uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if term != w.term {
		w.term, w.began, w.asked, w.fault = term, time.Now(), time.Time{}, nil
	}
	return term != 0
}

// due reports whether the component has to be asked now.
func (w *Watcher) due() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.component.beats && time.Since(w.beat) < quiet {
		w.asked, w.fault = time.Time{}, nil
		return false
	}
	return time.Since(w.asked) >= askEvery
}

// ask asks the component whether it works.
func (w *Watcher) ask(ctx context.Context) {
	asked := time.Now()
	limited, cancel := context.WithTimeout(ctx, askTime)
	defer cancel()
	fault := w.component.ask(limited)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked, w.fault = asked, fault
	if fault == nil || errors.Is(fault, ErrHalted) {
		w.learn(fault == nil, asked)
	}
}

// verdict says whether the component counts as missing, or is known to be back. There is a time in which
// neither is true.
func (w *Watcher) verdict() (missing, back bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	last := w.alive
	if last.Before(w.began) {
		last = w.began
	}
	missing = time.Since(last) >= w.component.silence || (w.component.beats && w.halted())
	return missing, !missing && w.ready && time.Since(w.alive) < w.component.silence
}

// halted reports whether the last word of the component was that it is halted, and still counts. The
// caller holds the lock.
func (w *Watcher) halted() bool {
	return !w.said.IsZero() && !w.ready && time.Since(w.said) < quiet
}

// signal has the installation halted or the halt ended. What fails now is due again at the next look.
func (w *Watcher) signal(ctx context.Context, missing bool) {
	_, err := w.node.Propose(ctx, halts.Command{Signal: &halts.Signal{
		ID: wire.NewID(), Reason: w.component.reason, Effect: w.component.effect, Missing: missing,
		Minutes: w.minutes, Origin: origin(),
	}})
	about := []any{"component", w.component.name, "reason", string(w.component.reason)}
	switch {
	case err != nil:
		w.log.Warn("a halt that is due could not be changed", append(about, "error", err)...)
	case missing:
		w.log.Warn("a part of the trust kernel is missing: its halt is in force", append(about, "error", w.Fault())...)
	default:
		w.log.Info("a part of the trust kernel is back: its halt ends after an observation", about...)
	}
}

// origin is a run of its own for what K14 does by itself.
func origin() halts.Origin {
	return halts.Origin{Run: wire.NewID(), Purpose: halts.Purpose}
}

// Fault says what an administrator has to know about the component or the way to it, or nothing. The
// installation can go on nevertheless: a missing way for heartbeats is not a missing component.
func (w *Watcher) Fault() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	silent := time.Since(w.beat).Truncate(time.Second)
	switch {
	case w.halted():
		return fmt.Errorf("%s: %w", w.component.name, ErrHalted)
	case w.fault != nil:
		return fmt.Errorf("%s gives no sign of life: %w", w.component.name, w.fault)
	case w.component.beats && silent >= quiet && !w.asked.IsZero():
		return fmt.Errorf("no heartbeat of %s for %s, but it answers that it works", w.component.name, silent)
	case w.component.beats && silent >= quiet:
		return fmt.Errorf("no heartbeat of %s for %s", w.component.name, silent)
	}
	return nil
}
