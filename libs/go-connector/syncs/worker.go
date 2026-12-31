// The timetable: which sync is due, and what follows when one ends early.

package syncs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	// purpose is that of every call to K09: nobody is behind indexing.
	purpose = "system.ingest"
	// glance is the pause after which a worker that has nothing to do looks whether that has changed. It is
	// also the first pause after a sync that ended early.
	glance = time.Minute
	// doublings bounds how often the pause after such a sync doubles.
	doublings = 10
)

// errIdle says that there is nothing to do, because an administrator wants it so.
var errIdle = errors.New("the source is stopped or only asked live")

// unfit says that the source is not one for this worker. Only an administrator can change that.
type unfit struct{ reason string }

func (u *unfit) Error() string { return u.reason }

// Run syncs at the times of the timetable until the context ends.
func (w *Worker) Run(ctx context.Context) error {
	ctx = connector.WithWaiting(ctx, w.status.throttle)
	var wanted Kind
	for {
		pause := w.turn(ctx, wanted)
		select {
		case <-ctx.Done():
			return nil
		case wanted = <-w.asked:
		case <-time.After(pause):
			wanted = ""
		}
	}
}

// Start lets a sync begin now instead of at its time. While one runs, it is refused.
func (w *Worker) Start(kind Kind) error {
	if !w.status.isRunning() {
		select {
		case w.asked <- kind:
			return nil
		default:
		}
	}
	return w.Problems.New("conflict.source_state")
}

// turn does the next sync and returns the pause until the one after it.
func (w *Worker) turn(ctx context.Context, wanted Kind) time.Duration {
	started := time.Now()
	w.status.begin()
	fault := w.sync(ctx, wanted, started)
	if ctx.Err() != nil {
		return 0
	}
	idle := errors.Is(fault, errIdle)
	if idle {
		fault = nil
	}
	if w.status.ended(idle, fault) {
		w.Log.WarnContext(ctx, "source is not in step", "code", w.explained(fault).Code, "error", fault)
	}
	_, wrong := errors.AsType[*unfit](fault)
	switch {
	case idle || wrong:
		return min(glance, w.Interval)
	case fault != nil:
		w.setbacks = min(w.setbacks+1, doublings)
		return min(glance<<(w.setbacks-1), w.Interval)
	}
	w.setbacks = 0
	return time.Until(started.Add(w.Interval))
}

// sync does what is due now.
func (w *Worker) sync(ctx context.Context, wanted Kind, started time.Time) error {
	each := &run{Worker: w, call: callctx.NewCall(purpose), started: started}
	if err := each.prepare(ctx); err != nil {
		return err
	}
	kind := w.due(each.source, each.state, wanted)
	w.Log.InfoContext(ctx, "sync begins", "kind", string(kind))
	err := each.do(ctx, kind)
	each.report(ctx, kind, err)
	return err
}

// due returns the kind of the next sync. A full one repairs what others have missed. When an administrator
// has changed the source, K09 may take items now that it refused before, and only a full sync finds them.
func (w *Worker) due(source Source, state State, wanted Kind) Kind {
	switch {
	case state.LastFullSync.IsZero() || state.Token == "" || source.Changed.After(state.LastFullSync) ||
		time.Since(state.LastFullSync) >= w.Complete:
		return Full
	case wanted != "":
		return wanted
	}
	return Delta
}

// explained returns a fault as an error of K09.
func (w *Worker) explained(fault error) *problem.Problem {
	if _, wrong := errors.AsType[*unfit](fault); wrong {
		return w.Problems.New("invalid.source", problem.WithCause(fault))
	}
	if errors.Is(fault, connector.ErrAway) {
		return w.Problems.New("unavailable.provider", problem.WithCause(fault))
	}
	return w.Problems.From(fault)
}

// prepare asks K09 for the source and how far it has it.
func (r *run) prepare(ctx context.Context) error {
	err := r.patiently(ctx, func(ctx context.Context) (err error) {
		r.source, err = r.Keeper.Own(ctx)
		return err
	})
	sharing, shares := r.Adapter.(connector.Sharing)
	switch {
	case is(err, "invalid.not_found"):
		return &unfit{"no source names this worker as its connector"}
	case err != nil:
		return err
	case r.source.Standard != r.Standard:
		return &unfit{fmt.Sprintf("the source has the standard %s, not %s", r.source.Standard, r.Standard)}
	case r.source.Stopped || r.source.Mode == liveOnly:
		return errIdle
	case r.source.Mode == takenOver && shares:
		r.sharing = sharing
	case r.source.Mode != mapped:
		return &unfit{fmt.Sprintf("this worker cannot read rights for the rights mode %s", r.source.Mode)}
	}
	err = r.patiently(ctx, func(ctx context.Context) (err error) {
		r.state, err = r.Keeper.State(ctx, r.source.ID)
		return err
	})
	if err != nil {
		return err
	}
	r.looked = r.state.CompleteUntil
	r.status.reached(r.state)
	if !r.begun {
		r.before, r.begun = r.state.LeftOut, true
	}
	return nil
}
