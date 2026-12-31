// The way of a call through its candidates (K10 LLD 3.3).

package calls

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

const (
	// maxModels is the number of models that one call may try: the first and two others.
	maxModels = 3
	// spare is how much longer than the call its reservation lasts.
	spare = time.Minute
	// proving is the time that the proof of a call needs while the token behind it is still valid.
	proving = 5 * time.Second
)

// Reasons against a model that show only while a call is under way (K10 LLD 3.6).
const (
	byHealth  = "health"
	byMasking = "masking"
	byBudget  = "budget"
)

// Engine carries out calls.
type Engine struct {
	Catalogue Catalogue
	Steps     steps.Tokens
	Router    *routing.Router
	Health    *health.Providers
	Masking   masking.Guard
	Carrier   Carrier
	Budgets   Budgets
	Chain     Chain
	Problems  *problem.Catalogue
}

// task is what the models of a call have to do.
type task interface {
	// mask makes the version without personal data, for the models that must not have any.
	mask(ctx context.Context, finder masking.Finder) error
	// work lets a model do the task, with the masked version if it needs that. It calls heard with every
	// part of the answer that comes before its end.
	work(ctx context.Context, candidate routing.Candidate, heard func()) (used, error)
}

// used is what a model has used for a call, as far as anybody knows.
type used struct {
	// tokens are missing when the provider gave no numbers.
	tokens *Tokens
	// written is the length of the answer so far in bytes.
	written int
	// sent says that a part of the answer has gone to the caller.
	sent bool
	// output is the hash of the answer so far; vectors have none.
	output wire.Hash
}

// carryOut tries the candidates in their order until one has given a complete answer or no other may
// follow. The answer counts only with the proof that this returns (I-03).
func (e *Engine) carryOut(ctx context.Context, plan *Plan, task task) (*Done, error) {
	run := e.start(plan)
	run.task = task
	for _, candidate := range plan.route.Candidates {
		if run.exhausted() {
			break
		}
		attempt, reason, err := run.begin(ctx, candidate)
		if err != nil {
			run.failure = run.why(ctx, err)
			break
		}
		if reason != "" {
			run.left = append(run.left, routing.LeftOut{Model: candidate.Model.ID, Reason: reason})
			continue
		}
		if !run.try(ctx, candidate, attempt) {
			break
		}
	}
	if run.done == nil && run.failure == nil {
		if run.last == nil {
			return nil, run.refuse(ctx, run.missing())
		}
		run.failure = e.Problems.New("unavailable.providers", because(run.last))
	}
	return run.finish(ctx)
}

// run is a call on its way.
type run struct {
	*Engine
	*Plan
	task   task
	limits routing.Limits
	// until is when the call has to be over.
	until time.Time
	left  []routing.LeftOut
	// masked says whether the task could be masked; it is missing until a model needs that.
	masked *bool
	// ceiling is the cost that a budget has refused; only cheaper models can follow.
	ceiling float64
	held    *reservation
	entries []Entry
	// last is why the last model gave no answer; another one could.
	last *problem.Problem
	// One of these two ends the call.
	done    *Done
	failure *problem.Problem
}

// reservation is what K16 keeps free for the call.
type reservation struct {
	id    wire.ID
	cents float64
}

// start begins a run.
func (e *Engine) start(plan *Plan) *run {
	limits := routing.LimitsOf(plan.call.Task)
	until := time.Now().Add(limits.Whole)
	if last := plan.call.Until.Add(-proving); !plan.call.Until.IsZero() && last.Before(until) {
		until = last
	}
	return &run{
		Engine: e, Plan: plan, limits: limits, until: until,
		left: slices.Clone(plan.route.LeftOut), ceiling: math.Inf(1),
	}
}

// begin gets everything ready for a call to a model, or returns the reason why the model cannot take
// it now.
func (r *run) begin(ctx context.Context, candidate routing.Candidate) (*health.Attempt, string, error) {
	if candidate.Cost >= r.ceiling {
		return nil, byBudget, nil
	}
	attempt, up := r.Health.Begin(candidate.Provider.ID, candidate.Model.ID)
	if !up {
		return nil, byHealth, nil
	}
	reason, err := r.prepare(ctx, candidate)
	if reason != "" || err != nil {
		attempt.End(health.Nothing, 0)
		return nil, reason, err
	}
	return attempt, "", nil
}

// prepare masks the task if the model needs that, and makes sure that the call can be paid.
func (r *run) prepare(ctx context.Context, candidate routing.Candidate) (reason string, err error) {
	if !candidate.Unmasked() && !r.mask(ctx) {
		return byMasking, context.Cause(ctx)
	}
	granted, err := r.reserve(ctx, candidate)
	if err != nil || granted {
		return "", err
	}
	r.ceiling = candidate.Cost
	return byBudget, nil
}

// mask masks the task for the first model that needs that, and for all that follow. It reports whether
// that has worked. If not, no model gets the task that needs it masked; there is no way around it.
func (r *run) mask(ctx context.Context) bool {
	if r.masked == nil {
		bounded, end := context.WithDeadline(ctx, r.until)
		defer end()
		r.masked = new(r.task.mask(bounded, r.Masking.In(r.call.Area)) == nil)
	}
	return *r.masked
}

// reserve makes sure that enough is reserved for a model. What was reserved for a model that did not
// answer serves the next one, if it is enough.
func (r *run) reserve(ctx context.Context, candidate routing.Candidate) (bool, error) {
	if r.held != nil && r.held.cents >= candidate.Cost {
		return true, nil
	}
	if r.held != nil {
		r.Budgets.Release(ctx, r.held.id)
		r.held = nil
	}
	id, granted, err := r.Budgets.Reserve(ctx, Estimate{
		Cents: candidate.Cost, Task: r.call.Task, Model: candidate.Model.ID, Lease: r.limits.Whole + spare,
	})
	if err != nil || !granted {
		return false, err
	}
	r.held = &reservation{id, candidate.Cost}
	return true, nil
}

// exhausted reports whether the call has used up its attempts or its time.
func (r *run) exhausted() bool {
	return len(r.entries) == maxModels || !time.Now().Before(r.until)
}

// missing returns the reason to refuse a call that no candidate could take.
func (r *run) missing() string {
	leftFor := func(reason string) bool {
		return slices.ContainsFunc(r.left, func(each routing.LeftOut) bool { return each.Reason == reason })
	}
	switch {
	case !time.Now().Before(r.until):
		return tooLate
	case leftFor(byMasking):
		return "unavailable.masking"
	case leftFor(byBudget):
		return "forbidden.budget"
	}
	return "unavailable.providers"
}

// refuse ends a call that no provider has got.
func (r *run) refuse(ctx context.Context, reason string) error {
	entry := r.entry()
	entry.Result, entry.Reason = refused, reason
	r.entries, r.failure = append(r.entries, entry), r.Problems.New(reason)
	_, err := r.finish(ctx)
	return err
}

// finish gives back what is reserved and not needed, and proves all attempts together. That has to be
// done however the call ended.
func (r *run) finish(ctx context.Context) (*Done, error) {
	ctx, end := afterwards(ctx)
	defer end()
	if r.held != nil {
		r.Budgets.Release(ctx, r.held.id)
	}
	step := r.call.Step.End(r.failure)
	if len(r.entries) == 0 && step == nil {
		return nil, r.failure
	}
	left := names(r.left)
	for index := range r.entries {
		r.entries[index].LeftOut = left
	}
	proofs, err := r.Chain.Prove(ctx, r.entries, step)
	if err != nil {
		return nil, err
	}
	// The caller gets the entry about the last model, or that about the step if no model was asked.
	proof := proofs[max(len(r.entries), 1)-1]
	if r.failure != nil {
		// The problem can be that of a halt, which all calls share.
		failure := *r.failure
		failure.Evidence = &proof
		return nil, &failure
	}
	r.done.Evidence = proof
	return r.done, nil
}

// entry returns an entry with what is the same for all attempts of the call.
func (r *run) entry() Entry {
	return Entry{
		Task: r.call.Task, DataClass: r.call.DataClass, Rules: r.route.Rules, Prompt: r.call.Prompt,
		Fallbacks: len(r.entries),
	}
}

// why returns the problem behind an error. What has ended the context counts before what somebody made
// of that end.
func (r *run) why(ctx context.Context, err error) *problem.Problem {
	cause := context.Cause(ctx)
	if cause == nil {
		return r.Problems.From(err)
	}
	if reason, known := problem.As(cause); known {
		return reason
	}
	if errors.Is(cause, context.DeadlineExceeded) {
		return r.Problems.New("unavailable.deadline", problem.WithCause(err))
	}
	// The caller has left, or the unit stops. Nobody gets this problem any more.
	return r.Problems.New("internal.unexpected", problem.WithCause(context.Canceled))
}

// because makes a problem of K10 the cause of another one, so that both have the same origin.
func because(cause *problem.Problem) problem.Option {
	return func(p *problem.Problem) {
		origin := cause.First()
		p.Origin, p.Hops = &origin, cause.Hops
		problem.WithCause(cause)(p)
	}
}
