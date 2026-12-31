// The steps of the tests at K06 (K08 LLD 4.1). Every step is short and starts from the database, so that either
// instance can take the next one. What an instance has begun and not finished becomes due again.

package runs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
)

const (
	// purpose is that of everything K08 does for a test without a person.
	purpose = "system.agent-test"
	// poll is the time between two looks at a test.
	poll = 2 * time.Second
	// full is how long tests wait after K06 had no free place.
	full = 10 * time.Second
	// lease is how long a step may take; afterwards somebody else takes the test.
	lease = time.Minute
)

// Store is what the runner needs of the database.
type Store interface {
	Records
	Queue
	Changes
}

// Runner does everything that a run needs after its beginning.
type Runner struct {
	store    Store
	runtime  Runtime
	problems *problem.Catalogue
	log      *slog.Logger
	// places bounds the steps at the same time. Each waits for K06.
	places chan struct{}

	tests, verdicts rounds

	mu sync.Mutex
	// rest is the time until which no test begins, because K06 had no free place.
	rest time.Time
}

// NewRunner returns the runner of an instance. The number is that of the tests that may run at the same time.
func NewRunner(store Store, runtime Runtime, problems *problem.Catalogue, log *slog.Logger, atOnce int) *Runner {
	return &Runner{
		store: store, runtime: runtime, problems: problems, log: log, places: make(chan struct{}, atOnce),
		tests:    rounds{what: "tests of agents", log: log},
		verdicts: rounds{what: "verdicts of test runs", log: log},
	}
}

// Tests takes the steps of tests as long as the unit runs.
func (r *Runner) Tests(ctx context.Context) error {
	var steps sync.WaitGroup
	defer steps.Wait()
	r.tests.run(ctx, func() (bool, error) {
		select {
		case <-ctx.Done():
			return false, nil
		case r.places <- struct{}{}:
		}
		step, err := r.store.Next(ctx, r.mayBegin(), time.Now().Add(lease))
		if err != nil || step == nil {
			<-r.places
			return false, err
		}
		steps.Go(func() {
			defer func() { <-r.places }()
			r.take(ctx, *step)
		})
		return true, nil
	})
	return nil
}

// TestsWait returns why no test goes on; it is a notice for the health report.
func (r *Runner) TestsWait() error { return r.tests.waiting() }

// mayBegin reports whether K06 can have a free place.
func (r *Runner) mayBegin() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Now().After(r.rest)
}

// during returns the context of a step of a test run. All its steps are one run for K13 and K15, whichever
// instance takes them.
func during(ctx context.Context, run wire.ID) (context.Context, context.CancelFunc) {
	call := callctx.NewCall(purpose)
	call.Run = run
	return callctx.With(ctx, call)
}

// take does what is due after a test. A step that fails comes again when its time is over.
func (r *Runner) take(ctx context.Context, step Step) {
	ctx, end := during(ctx, step.Run)
	defer end()
	work := r.look
	switch {
	case step.Over:
		work = r.giveUp
	case step.Session == "":
		work = r.begin
	}
	if err := work(ctx, step); err != nil && ctx.Err() == nil {
		r.log.Warn("a step of a test has failed and comes again", "id", step.ID, "error", err)
	}
}

// begin has K06 run a test.
func (r *Runner) begin(ctx context.Context, step Step) error {
	run, err := r.store.Run(ctx, step.Run)
	if err != nil || run == nil {
		return err
	}
	session, err := r.runtime.Start(ctx, step.ID, run.Plan.order(step.Test))
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrFull):
		r.mu.Lock()
		r.rest = time.Now().Add(full)
		r.mu.Unlock()
		return r.store.Settle(ctx, step, step.waits(full))
	case err != nil:
		return r.abort(ctx, step.Run, err)
	}
	return r.store.Settle(ctx, step, step.runs(session))
}

// look asks K06 whether a test has ended, and grades it then.
func (r *Runner) look(ctx context.Context, step Step) error {
	ended, err := r.runtime.Look(ctx, step.Session)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrLost):
		return r.store.Settle(ctx, step, step.ended(grading.Unknown("k06 does not know the test any more"), nil))
	case err != nil:
		return r.abort(ctx, step.Run, err)
	case ended == nil:
		return r.store.Settle(ctx, step, step.runs(step.Session))
	}
	run, err := r.store.Run(ctx, step.Run)
	if err != nil || run == nil {
		return err
	}
	answered, err := r.store.Answered(ctx, step.ID)
	if err != nil {
		return err
	}
	found, err := grading.Grade(*run.Plan.Case(step.Case), *ended, answered)
	if err != nil {
		return r.abort(ctx, step.Run, err)
	}
	return r.store.Settle(ctx, step, step.ended(found, ended.Transcript))
}

// giveUp stops a test that nobody needs any more. If K06 does not hear it, the test ends at its own limits.
func (r *Runner) giveUp(ctx context.Context, step Step) error {
	if step.Session != "" {
		if err := r.runtime.Stop(ctx, step.Session); err != nil && !errors.Is(err, ErrLost) {
			r.log.Warn("a test that nobody needs goes on at k06", "id", step.ID, "error", err)
		}
	}
	return r.store.Settle(ctx, step, step.ended(grading.Unknown("the run has ended before the test"), nil))
}
