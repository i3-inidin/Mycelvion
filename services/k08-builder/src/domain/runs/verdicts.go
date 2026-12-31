// The end of runs: with a verdict that is proven first, or without one (K08 LLD 4.1).

package runs

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// unproven says that a verdict is not in the evidence chain, and why.
type unproven struct{ reason error }

// Error implements error.
func (u *unproven) Error() string { return "the verdict has no proof: " + u.reason.Error() }

// Unwrap returns the reason.
func (u *unproven) Unwrap() error { return u.reason }

// Verdicts ends the runs whose tests have all ended, as long as the unit runs.
func (r *Runner) Verdicts(ctx context.Context) error {
	r.verdicts.run(ctx, func() (bool, error) { return r.decide(ctx) })
	return nil
}

// VerdictsWait returns why no run gets its verdict; it is a notice for the health report.
func (r *Runner) VerdictsWait() error { return r.verdicts.waiting() }

// decide looks at one run whose tests have all ended and reports whether there was one. Without the proof of
// its verdict the run ends without one.
func (r *Runner) decide(ctx context.Context) (bool, error) {
	var about *Run
	err := r.store.Change(ctx, func(book Book) error {
		run, err := book.Finished(ctx)
		if err != nil || run == nil {
			return err
		}
		about = run
		tests, err := book.Tests(ctx, run.ID)
		if err != nil {
			return err
		}
		ctx, end := during(ctx, run.ID)
		defer end()
		_, err = run.judged(tests).settle(ctx, book)
		return err
	})
	if missing, is := errors.AsType[*unproven](err); is && ctx.Err() == nil {
		return true, r.abort(ctx, about.ID, missing.reason)
	}
	return about != nil, err
}

// settle saves a run that has its report. The proof of a verdict comes before everything else: without it
// nothing is saved (I-03).
func (r Run) settle(ctx context.Context, book Book) (Run, error) {
	if r.State == Review {
		return r, book.SaveRun(ctx, r)
	}
	text, err := wire.Canonical(r.Report)
	if err != nil {
		return Run{}, fmt.Errorf("report of test run %s: %w", r.ID, err)
	}
	r.ReportHash, r.Ended = wire.SHA256(text), wire.Now()
	proof, err := book.Prove(ctx, r)
	if err != nil {
		return Run{}, &unproven{err}
	}
	r.Evidence = &proof
	return r, book.Conclude(ctx, r)
}

// abort ends a run without a verdict, because something that it needs has failed. Its tests at K06 are
// stopped when somebody looks after them.
func (r *Runner) abort(ctx context.Context, id wire.ID, reason error) error {
	code := r.problems.From(reason).Code
	return r.store.Change(ctx, func(book Book) error {
		run, err := book.Run(ctx, id)
		if err != nil || run == nil || run.State != Running {
			return err
		}
		r.log.Warn("a test run ends without a verdict", "id", id, "code", code, "error", reason)
		return book.SaveRun(ctx, run.aborted(code))
	})
}
