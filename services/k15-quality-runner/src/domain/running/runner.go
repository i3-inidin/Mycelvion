// The runner: it looks for what is due, and carries out one run after the other.

package running

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

const (
	// purpose is that of the questions, the same as when a person asks at K01.
	purpose = "answer-question"
	// pause is the time between two looks for what is due.
	pause = time.Minute
	// patience is how long one question may take with everything around it.
	patience = 2 * time.Minute
)

// Settings are what the operator has decided.
type Settings struct {
	Sets     []testsets.Set
	Schedule Schedule
	// Launched is the first day of regular use; the zero time when there is none.
	Launched time.Time
}

// Parts are what the runner works with.
type Parts struct {
	Assistant Assistant
	Chain     Chain
	Records   Records
	// Catalogue has the errors of the unit.
	Catalogue *problem.Catalogue
	Log       *slog.Logger
}

// Runner carries out the runs of an installation.
type Runner struct {
	Settings
	Parts
	// wanted has the run that a person has started. There is at most one, because only one run takes place.
	wanted chan task
}

// task is a run that has begun, with its test set.
type task struct {
	run Run
	set testsets.Set
}

// New returns a runner.
func New(settings Settings, parts Parts) *Runner {
	return &Runner{Settings: settings, Parts: parts, wanted: make(chan task, 1)}
}

// Start begins a run that a person wants. It goes on in Work.
func (r *Runner) Start(ctx context.Context, set testsets.Set) (Run, error) {
	begun, err := r.begin(ctx, set, Manual)
	if err != nil {
		return Run{}, err
	}
	select {
	case r.wanted <- begun:
		return begun.run, nil
	case <-ctx.Done():
		// Nobody carries it out, so Tidy ends it.
		return Run{}, ctx.Err()
	}
}

// Work carries out what is due and what people start, until the unit ends.
func (r *Runner) Work(ctx context.Context) error {
	for {
		if err := r.round(ctx); err != nil && ctx.Err() == nil {
			r.Log.WarnContext(ctx, "quality runs cannot be looked after", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case begun := <-r.wanted:
			r.carryOut(ctx, begun)
		case <-time.After(pause):
		}
	}
}

// round carries out what is due, one test set after the other.
func (r *Runner) round(ctx context.Context) error {
	if err := r.Records.Tidy(ctx); err != nil {
		return err
	}
	for _, set := range r.Sets {
		last, err := r.Records.Last(ctx, set.Name)
		if err != nil {
			return err
		}
		reason, due := r.Schedule.Due(last, time.Now())
		if !due {
			continue
		}
		begun, err := r.begin(ctx, set, reason)
		if errors.Is(err, ErrRunning) {
			// Somebody was faster. This one is still due when that run has ended.
			return nil
		}
		if err != nil {
			return err
		}
		r.carryOut(ctx, begun)
	}
	return nil
}

// begin keeps a new run as the one that takes place.
func (r *Runner) begin(ctx context.Context, set testsets.Set, reason Reason) (task, error) {
	run := Run{
		ID: wire.NewID(), TestSet: set.Name, Version: set.Version, Area: wire.Area(set.Area),
		Platform: r.Schedule.Platform, Reason: reason, State: Running, Questions: len(set.Questions()),
		Started: time.Now(),
	}
	return task{run, set}, r.Records.Begin(ctx, run)
}

// carryOut asks the questions of a run that has begun, and keeps what came of it. When the unit ends in
// between, its last work in the database says so about the run.
func (r *Runner) carryOut(ctx context.Context, begun task) {
	run, log := begun.run, r.Log.With("run", begun.run.ID, "test_set", begun.run.TestSet)
	log.InfoContext(ctx, "a quality run begins", "reason", run.Reason, "count", run.Questions)
	err := r.examine(ctx, &run, begun.set)
	switch {
	case err == nil:
		missed := func(result judging.Result) bool { return !result.Met }
		log.InfoContext(ctx, "a quality run is complete", "count", len(run.Results),
			"outcome", outcome(!slices.ContainsFunc(run.Results, missed)))
	case ctx.Err() != nil:
		log.WarnContext(ctx, "a quality run ends with the unit")
	case errors.Is(err, ErrEnded):
		log.WarnContext(ctx, "a quality run was silent for too long")
	default:
		run.State, run.Ended, run.Error = Failed, time.Now(), r.Catalogue.From(err).First().Code
		log.WarnContext(ctx, "a quality run has failed", "error", err)
		if err := r.Records.Fail(ctx, run); err != nil {
			log.WarnContext(ctx, "the end of a quality run is not kept", "error", err)
		}
	}
}

// outcome says in a word whether all targets of a run are met.
func outcome(met bool) string {
	if met {
		return "met"
	}
	return "missed"
}

// examine asks all questions of a run, judges the answers and keeps the results.
func (r *Runner) examine(ctx context.Context, run *Run, set testsets.Set) error {
	questions := set.Questions()
	verdicts, entries := make([]judging.Verdict, len(questions)), make([][]wire.EvidenceRef, len(questions))
	for index, question := range questions {
		var err error
		if verdicts[index], entries[index], err = r.ask(ctx, question); err != nil {
			return fmt.Errorf("case %s: %w", question.Case.Name, err)
		}
		if err := r.Records.Alive(ctx, run.ID); err != nil {
			return err
		}
	}
	chain, err := r.prove(ctx, run.ID, verdicts, entries)
	if err != nil {
		return fmt.Errorf("entries of the answers: %w", err)
	}
	before, err := r.Records.Verdicts(ctx, set.Name)
	if err != nil {
		return err
	}
	run.State, run.Ended = Completed, time.Now()
	run.Results = judging.Results(verdicts, chain, judging.Targets(r.Launched, run.Ended))
	return r.Records.Complete(ctx, *run, verdicts, judging.Regressions(before, verdicts))
}

// ask asks one question in a run of its own. It returns what came of it, and the entries that the answer
// names in the evidence chain.
func (r *Runner) ask(
	ctx context.Context, question testsets.Question,
) (judging.Verdict, []wire.EvidenceRef, error) {
	content, err := question.Case.Content()
	if err != nil {
		return judging.Verdict{}, nil, err
	}
	call := callctx.NewCall(purpose)
	call.Deadline = time.Now().Add(patience)
	own, end := callctx.With(ctx, call)
	defer end()
	answer, err := r.Assistant.Ask(own, question)
	if err == nil {
		// A question that the end of the unit has cut off is not one without an answer.
		err = ctx.Err()
	}
	if err != nil {
		return judging.Verdict{}, nil, err
	}
	verdict := judging.Judge(question, answer)
	verdict.Content, verdict.Run = content, call.Run
	return verdict, answer.Entries, nil
}

// prove looks for the entries of all answers in the evidence chain and notes for every question whether
// one is missing. It begins with the newest ones: then only the first look has to wait for a checkpoint.
func (r *Runner) prove(
	ctx context.Context, run wire.ID, verdicts []judging.Verdict, entries [][]wire.EvidenceRef,
) (judging.Chain, error) {
	var found judging.Chain
	for index, named := range slices.Backward(entries) {
		missing, err := r.Chain.Missing(ctx, named)
		if err != nil {
			return judging.Chain{}, err
		}
		found.Checked += len(named)
		found.Missing += len(missing)
		if len(missing) > 0 {
			verdicts[index].Reasons = append(verdicts[index].Reasons, judging.EvidenceGap)
		}
		if err := r.Records.Alive(ctx, run); err != nil {
			return judging.Chain{}, err
		}
	}
	return found, nil
}
