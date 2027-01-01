// One model works on a call: how long K10 waits for it, and what follows from its end (K10 LLD 3.3 and
// 3.4).

package calls

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

const (
	// closing bounds what has to be done after a call.
	closing = 10 * time.Second

	timedOut = "unavailable.provider_timeout"
	tooLate  = "unavailable.deadline"
	// cancelled is the reason in the evidence when nobody waits for the answer any more.
	cancelled = "cancelled"
)

// passing are the failures after which another model may follow, with what each says about the
// provider. The last ones are faults of our own configuration or of K18: the breaker must not hide
// them. Every other failure ends the call.
var passing = map[string]health.Outcome{
	timedOut:                      health.Fails,
	"unavailable.provider_busy":   health.Fails,
	"unavailable.provider_failed": health.Fails,
	"unavailable.credential":      health.Nothing,
	"unavailable.not_built":       health.Nothing,
	"forbidden.provider_host":     health.Nothing,
	"halted.keys":                 health.Nothing,
}

// try lets a model work on the call and notes what became of it. It reports whether another model may
// follow.
func (r *run) try(ctx context.Context, candidate routing.Candidate, attempt *health.Attempt) (again bool) {
	bounded, end := context.WithCancelCause(ctx)
	defer end(nil)
	waiting := &patience{end: end, problems: r.Problems, part: r.limits.Part, until: r.until}
	waiting.next()
	defer waiting.stop()
	begun := false
	heard := func() {
		waiting.next()
		if !begun {
			begun = true
			attempt.Answered()
		}
	}
	used, err := r.ask(bounded, candidate, heard)
	if err == nil {
		// A complete answer can be empty, or come as a whole.
		heard()
	}
	entry := r.open
	entry.Result = complete
	if err == nil {
		attempt.End(health.Works, 0)
	} else {
		again = r.fail(r.why(bounded, err), attempt, &entry, begun, used.sent)
	}
	if begun {
		usage := r.charge(ctx, candidate, used)
		entry.TokensIn, entry.TokensOut, entry.Estimated = usage.Input, usage.Output, usage.Estimated
		entry.Cents, entry.Output = &usage.Cents, used.output
		if err == nil {
			r.done = &Done{
				Model: entry.Model, Provider: entry.Provider, Usage: usage, Masked: entry.Masked,
				Fallbacks: entry.Fallbacks,
			}
		}
	}
	r.entries = append(r.entries, entry)
	return again
}

// ask lets the model do the task, unless nobody waits for that any more.
func (r *run) ask(ctx context.Context, candidate routing.Candidate, heard func()) (used, error) {
	if err := ctx.Err(); err != nil {
		return used{}, err
	}
	return r.task.work(ctx, candidate, heard)
}

// fail draws the consequences of an attempt without a complete answer. It reports whether another
// model may follow: never after a part of an answer went to the caller, because nobody gets an answer
// that two models wrote.
func (r *run) fail(
	failure *problem.Problem, attempt *health.Attempt, entry *Entry, begun, sent bool,
) (again bool) {
	reason := strings.TrimPrefix(failure.Code, r.Problems.Component()+".")
	outcome, passes := passing[reason]
	attempt.End(outcome, failure.RetryAfter)
	gone := errors.Is(failure, context.Canceled)
	switch {
	case gone || reason == tooLate || reason == "halted.halt" || reason == "halted.halt_state":
		entry.Result = stopped
	case begun:
		entry.Result = broken
	default:
		entry.Result = failed
	}
	if entry.Reason = reason; gone {
		entry.Reason = cancelled
	}
	switch {
	case !passes:
		r.failure = failure
	case sent:
		r.failure = r.Problems.New("unavailable.answer_broken", because(failure))
	default:
		r.last = failure
	}
	return r.failure == nil
}

// charge commits what a model has used. Without numbers of the provider K10 counts itself.
func (r *run) charge(ctx context.Context, candidate routing.Candidate, used used) Usage {
	tokens := used.tokens
	if tokens == nil {
		tokens = &Tokens{Input: r.call.Input, Output: routing.Tokens(used.written, 0)}
	}
	usage := Usage{
		Input: tokens.Input, Output: tokens.Output, Estimated: used.tokens == nil,
		Cents: candidate.Model.Prices.Cost(tokens.Input, tokens.Output),
	}
	ctx, end := afterwards(ctx)
	defer end()
	r.Budgets.Commit(ctx, r.held.id, Bill{Cents: usage.Cents, Model: candidate.Model.ID, Tokens: *tokens})
	r.held = nil
	return usage
}

// Longest returns the time of the longest call of any task type and that for one closing. A call that several
// providers have got can take some closings more, one for each cost and each entry.
func Longest() time.Duration { return routing.Longest() + closing }

// afterwards returns a context for what has to be done although a call is over: its cost has arisen,
// and the providers have its data.
func afterwards(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Deadline = time.Time{}
	lasting, stop := callctx.With(context.WithoutCancel(ctx), call)
	limited, end := context.WithTimeout(lasting, closing)
	return limited, func() {
		end()
		stop()
	}
}

// patience ends an attempt when K10 has waited too long for its provider.
type patience struct {
	end      context.CancelCauseFunc
	problems *problem.Catalogue
	// part is the longest wait for one part of an answer, until the end of the whole call.
	part  time.Duration
	until time.Time
	timer *time.Timer
}

// next gives the provider time for its next part. An answer that is merely long is no fault of the
// provider, nor is it one that attempts before have left it little time.
func (p *patience) next() {
	limit, reason := p.part, timedOut
	if rest := time.Until(p.until); rest < limit {
		limit, reason = rest, tooLate
	}
	p.stop()
	p.timer = time.AfterFunc(limit, func() { p.end(p.problems.New(reason)) })
}

// stop ends the waiting.
func (p *patience) stop() {
	if p.timer != nil {
		p.timer.Stop()
	}
}
