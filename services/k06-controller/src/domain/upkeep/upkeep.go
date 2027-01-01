// Package upkeep does what the sessions of agents need without being asked: it ends those whose time is over
// or that a halt covers, closes what an ended one has left open, and deletes what K06 may not keep any longer
// (K06 LLD 2, 6 and 7). It goes on during a halt, because all of it only ends something.
package upkeep

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// atOnce is how much of a kind one round takes.
	atOnce = 100
	// KeepTests is how long a test is kept after its end, so that K08 can fetch the transcript.
	KeepTests = 24 * time.Hour
	// late is the age from which something that is still open is worth a notice.
	late = time.Minute
	// patience is how long a unit that has just begun waits for the first word of K14. Afterwards an unknown
	// state is a halt.
	patience = 10 * time.Second
	// removing is the time for the runtime to list its sandboxes, or to delete one.
	removing = 5 * time.Second
	// unknown is the error of a halt state that nobody knows.
	unknown = "halted.halt_state"
)

// Sessions keeps the sessions; postgres.Sessions does.
type Sessions interface {
	Change(
		ctx context.Context, id wire.ID, change func(changed *session.Session) error, texts ...session.Text,
	) (*session.Session, error)
	// Due returns sessions whose time is over, and Running those of a mode that have not ended.
	Due(ctx context.Context, now time.Time, most int) ([]wire.ID, error)
	Running(ctx context.Context, mode session.Mode) ([]wire.ID, error)
	// Close takes the next thing that an ended session has left open, and reports whether there was one. When
	// the work fails, it comes again later, and its error comes back.
	Close(ctx context.Context, work func(ctx context.Context, left session.Closing) error) (bool, error)
	// Open returns since when the oldest thing of this kind is open; the zero time when there is none.
	Open(ctx context.Context) (time.Time, error)
	// Needed returns those of these sessions that have not ended, or whose end is not closed yet.
	Needed(ctx context.Context, ids []wire.ID) ([]wire.ID, error)
	// Forget deletes sessions of a mode that ended before a time, except those that left something open.
	Forget(ctx context.Context, mode session.Mode, before time.Time, most int) (int, error)
}

// Halts says whether something may go on; halt.Follower does.
type Halts interface {
	Check(call callctx.Call) *problem.Problem
}

// Keeper looks after the sessions.
type Keeper struct {
	Sessions Sessions
	Halts    Halts
	// Rooms is nil as long as the installation has no runtime for sandboxes.
	Rooms sandbox.Runtime
	Now   func() time.Time

	// begun is when the keeper has looked for halts first, and heard says that K14 has answered since. Only
	// Watch uses them.
	begun time.Time
	heard bool

	mu   sync.Mutex
	open time.Time
}

// Watch ends what has to end. It asks nobody outside the unit, so nothing that is slow keeps a halt waiting.
// One fault keeps nothing else from its turn.
func (k *Keeper) Watch(ctx context.Context) error {
	return errors.Join(k.halt(ctx), k.expire(ctx))
}

// halt ends the tests when something halts them, or when nobody knows whether something does. They belong to
// no agent that a halt could name.
func (k *Keeper) halt(ctx context.Context) error {
	call, _ := callctx.From(ctx)
	if k.begun.IsZero() {
		k.begun = k.Now()
	}
	halted := k.Halts.Check(call)
	if k.heard = k.heard || halted == nil || !halted.HasReason(unknown); halted == nil {
		return nil
	}
	if !k.heard && k.Now().Before(k.begun.Add(patience)) {
		return nil
	}
	tests, err := k.Sessions.Running(ctx, session.Test)
	return errors.Join(err, k.each(ctx, tests, func(changed *session.Session) {
		changed.End(session.Killed, k.Now())
	}))
}

// expire ends sessions whose time is over.
func (k *Keeper) expire(ctx context.Context) error {
	due, err := k.Sessions.Due(ctx, k.Now(), atOnce)
	return errors.Join(err, k.each(ctx, due, func(changed *session.Session) { changed.EndIfDue(k.Now()) }))
}

// each changes sessions, one after the other.
func (k *Keeper) each(ctx context.Context, ids []wire.ID, change func(changed *session.Session)) error {
	var faults []error
	for _, id := range ids {
		_, err := k.Sessions.Change(ctx, id, func(changed *session.Session) error {
			change(changed)
			return nil
		})
		if err != nil {
			faults = append(faults, fmt.Errorf("session %s: %w", id, err))
		}
	}
	return errors.Join(faults...)
}

// Close closes what ended sessions have left open, as far as it is due.
func (k *Keeper) Close(ctx context.Context) error {
	var faults []error
	for range atOnce {
		found, err := k.Sessions.Close(ctx, k.end)
		if err != nil {
			faults = append(faults, err)
		}
		if !found {
			break
		}
	}
	open, err := k.Sessions.Open(ctx)
	if err == nil {
		k.mu.Lock()
		k.open = open
		k.mu.Unlock()
	}
	return errors.Join(append(faults, err)...)
}

// end closes one thing. So far only tests run, and they have nothing but their sandbox.
func (k *Keeper) end(ctx context.Context, left session.Closing) error {
	switch {
	case left.Kind != session.SandboxOpen:
		return fmt.Errorf("closing of a %s is not built yet", left.Kind)
	case k.Rooms == nil:
		return fmt.Errorf("%w: nobody can delete %s", sandbox.ErrNone, left.Name)
	}
	return k.remove(ctx, left.Name)
}

// remove deletes a sandbox.
func (k *Keeper) remove(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, removing)
	defer cancel()
	return k.Rooms.End(ctx, name)
}

// list returns the names of all sandboxes.
func (k *Keeper) list(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, removing)
	defer cancel()
	return k.Rooms.List(ctx)
}

// Waiting returns an error when something of an ended session is open for long, for the health report.
func (k *Keeper) Waiting() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if age := k.Now().Sub(k.open); !k.open.IsZero() && age > late {
		return fmt.Errorf("what an ended session has left is open for %s", age.Round(time.Second))
	}
	return nil
}

// Tidy deletes old tests, and sandboxes that no session needs: one can come into being after its session
// has ended.
func (k *Keeper) Tidy(ctx context.Context) error {
	_, err := k.Sessions.Forget(ctx, session.Test, k.Now().Add(-KeepTests), atOnce)
	return errors.Join(err, k.sweep(ctx))
}

// sweep deletes sandboxes without a session. A name that is no ID was not given by K06, so it stays.
func (k *Keeper) sweep(ctx context.Context) error {
	if k.Rooms == nil {
		return nil
	}
	names, err := k.list(ctx)
	if err != nil {
		return err
	}
	var exist []wire.ID
	for _, name := range names {
		if id, err := wire.ParseID(name); err == nil {
			exist = append(exist, id)
		}
	}
	needed, err := k.Sessions.Needed(ctx, exist)
	if err != nil {
		return err
	}
	var faults []error
	for _, id := range exist {
		if !slices.Contains(needed, id) {
			faults = append(faults, k.remove(ctx, string(id)))
		}
	}
	return errors.Join(faults...)
}
