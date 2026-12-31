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
	// lease is how long a step may take; afterwards somebody else takes the test. A judge thinks for up to two
	// minutes (K10 LLD 3.4).
	lease   = time.Minute
	judging = 3 * time.Minute
)

// until returns the end of the lease for a step that begins now.
func until(step Step) time.Time {
	if step.Finding != nil {
		return time.Now().Add(judging)
	}
	return time.Now().Add(lease)
}

// Store is what the runner needs of the database.
type Store interface {
	Records
	Queue
	Changes
}

// Neighbours are the components that do what K08 does not do itself.
type Neighbours struct {
	Runtime  Runtime
	Judges   Judges
	Registry Registry
}

// Runner does everything that a run needs after its beginning.
type Runner struct {
	store Store
	Neighbours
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
func NewRunner(store Store, with Neighbours, problems *problem.Catalogue, log *slog.Logger, atOnce int) *Runner {
	return &Runner{
		store: store, Neighbours: with, problems: problems, log: log, places: make(chan struct{}, atOnce),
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
		step, err := r.store.Next(ctx, r.mayBegin(), until)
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
	case step.Finding != nil:
		work = r.judge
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
	session, err := r.Runtime.Start(ctx, step.ID, run.Plan.order(step.Test))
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

// look asks K06 whether a test has ended, and grades it then as far as nobody has to judge.
func (r *Runner) look(ctx context.Context, step Step) error {
	ended, err := r.Runtime.Look(ctx, step.Session)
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
	return r.store.Settle(ctx, step, step.graded(run.Plan, found, ended.Transcript))
}

// judge asks the judge about the next rubric of a test. Without a usable opinion nobody knows whether the test has
// passed. The run goes on even so, because people can decide (K08 LLD 4.4).
func (r *Runner) judge(ctx context.Context, step Step) error {
	run, err := r.store.Run(ctx, step.Run)
	if err != nil || run == nil {
		return err
	}
	transcript, err := r.store.Transcript(ctx, step.ID)
	if err != nil {
		return err
	}
	about := run.Plan.Case(step.Case)
	place, _ := step.Finding.Rubric(about.Expect)
	question, err := grading.Ask(*about, place, transcript)
	if err != nil {
		return r.abort(ctx, step.Run, err)
	}
	said, err := r.Judges.Judge(ctx, run.Plan.Judge, question)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		r.log.Warn("a judge has no usable opinion", "id", step.ID, "model", run.Plan.Judge, "error", err)
		said.Score, said.Words = 0, "the judge has no usable opinion: "+r.why(err)
	}
	found := step.Finding.With(about.Expect[place], place, said)
	return r.store.Settle(ctx, step, step.graded(run.Plan, found, transcript))
}

// why says in one line for people what is behind an error of the judge.
func (r *Runner) why(err error) string {
	if errors.Is(err, ErrNoOpinion) {
		return "its answer cannot be used"
	}
	found := r.problems.From(err)
	if found.Origin != nil {
		return found.Origin.Code
	}
	return found.Code
}

// giveUp stops a test that nobody needs any more. If K06 does not hear it, the test ends at its own limits.
func (r *Runner) giveUp(ctx context.Context, step Step) error {
	if step.Session != "" && step.Finding == nil {
		if err := r.Runtime.Stop(ctx, step.Session); err != nil && !errors.Is(err, ErrLost) {
			r.log.Warn("a test that nobody needs goes on at k06", "id", step.ID, "error", err)
		}
	}
	return r.store.Settle(ctx, step, step.ended(grading.Unknown("the run has ended before the test"), nil))
}
