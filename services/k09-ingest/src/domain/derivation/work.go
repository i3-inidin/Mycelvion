// The workers: which work they do next, and what becomes of work that failed.

package derivation

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	// purpose is that of every call a worker makes: the work is the second half of the ingest.
	purpose = "system.ingest"
	// limit bounds the time for one piece of work. Nobody else gets it before the lease is over.
	limit = 9 * time.Minute
	lease = 10 * time.Minute
	// idle is the pause when no work waits, blocked the one when something that all work needs is away.
	idle    = time.Second
	blocked = 5 * time.Second
	// returning bounds the time to give work back, also when the unit ends.
	returning = 5 * time.Second
	// counting lies between two counts of the work that is left.
	counting = 30 * time.Second
)

// pauses lie between the attempts when the work itself fails. After the attempt that follows the last
// pause somebody has to look at it.
var pauses = []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Minute, 2 * time.Hour}

// postponed says why a piece of work goes on later. That costs no attempt and holds up nothing else.
type postponed struct {
	pause  time.Duration
	reason error
	// refused is the choice of models under which K10 has refused, if that is the reason.
	refused knowledge.Choice
}

func (p *postponed) Error() string { return p.reason.Error() }
func (p *postponed) Unwrap() error { return p.reason }

// Work does one piece of work of a kind after the other until the context ends. While a halt covers the
// work, or something that it needs is away, all of this kind waits; nothing is left out.
func (s *Service) Work(ctx context.Context, kind knowledge.Work) error {
	obstacle := ""
	for {
		pause, err := s.next(ctx, kind)
		if ctx.Err() != nil {
			return nil
		}
		now := ""
		if err != nil {
			now = s.Problems.From(err).Code
		}
		switch now {
		case obstacle:
		case "":
			s.Log.InfoContext(ctx, "work goes on", "kind", string(kind))
		default:
			s.Log.WarnContext(ctx, "work waits", "kind", string(kind), "code", now, "error", err)
		}
		obstacle = now
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// Count reports how much work is left until the context ends.
func (s *Service) Count(ctx context.Context) error {
	for {
		if left, err := s.Records.Pending(ctx); err == nil {
			for work, pending := range left {
				s.Waiting.Set(float64(pending.Waiting), string(work))
				s.Refused.Set(float64(pending.Refused), string(work))
				s.GivenUp.Set(float64(pending.GivenUp), string(work))
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(counting):
		}
	}
}

// next does the work of a kind that has waited longest and returns the pause until the next one. An error
// is something that holds up all of it, not only this one.
func (s *Service) next(ctx context.Context, kind knowledge.Work) (time.Duration, error) {
	call := callctx.NewCall(purpose)
	call.Deadline = time.Now().Add(limit)
	if halted := s.Gate.Check(call); halted != nil {
		return blocked, halted
	}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	job, err := s.Records.Take(ctx, kind, lease)
	switch {
	case err != nil:
		return blocked, err
	case job == nil:
		return idle, nil
	}
	if err = s.do(ctx, *job); err == nil {
		if err = s.Records.Finish(ctx, *job); err != nil {
			return blocked, err
		}
		return 0, nil
	}
	return s.fail(ctx, *job, err)
}

// do does a piece of work. A panic becomes an error, so that one broken original does not end the unit
// again and again.
func (s *Service) do(ctx context.Context, job knowledge.Job) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			s.Log.ErrorContext(ctx, "work panicked", "kind", string(job.Work), "id", string(job.Object),
				"reason", fmt.Sprint(reason), "stack", string(debug.Stack()))
			err = errors.New("work panicked")
		}
	}()
	switch {
	case job.Work == knowledge.Remove:
		return s.remove(ctx, job.Object)
	case job.Attempt > len(pauses)+1:
		return errors.New("the attempts before had no end, perhaps because the unit ended over them")
	case job.Work == knowledge.Embed:
		return s.embed(ctx, job)
	case job.Work == knowledge.Publish:
		return s.publish(ctx, job)
	}
	return s.derive(ctx, job)
}

// fail gives work back that failed.
func (s *Service) fail(ctx context.Context, job knowledge.Job, failure error) (time.Duration, error) {
	setback := s.setback(ctx, job, failure)
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), returning)
	defer cancel()
	if err := s.Records.PutBack(bounded, job, setback); err != nil {
		return blocked, err
	}
	if _, later := errors.AsType[*postponed](failure); later {
		return 0, nil
	}
	if setback.Excused {
		return blocked, failure
	}
	said := "work failed"
	if setback.Final {
		said = "work given up"
	}
	s.Log.WarnContext(ctx, said, "kind", string(job.Work), "id", string(job.Object), "attempt", job.Attempt,
		"code", setback.Failure, "error", failure)
	return 0, nil
}

// setback says what becomes of work that failed. An attempt that a halt or a missing program ended does
// not count, and neither does one that ends with the unit. Everything else counts, also work that needs
// more than its time. A removal is never given up, because nothing of a deleted object may stay.
func (s *Service) setback(ctx context.Context, job knowledge.Job, failure error) knowledge.Setback {
	found := s.Problems.From(failure)
	if later, is := errors.AsType[*postponed](failure); is {
		return knowledge.Setback{Failure: found.Code, Pause: later.pause, Excused: true, Refused: later.refused}
	}
	passing := found.Class == problem.Halted || found.Class == problem.Unavailable
	removal := job.Work == knowledge.Remove
	switch ended := ctx.Err(); {
	case errors.Is(failure, ErrUnreadable):
		return knowledge.Setback{Failure: "unreadable", Final: true}
	case errors.Is(ended, context.Canceled):
		return knowledge.Setback{Failure: found.Code, Excused: true}
	case passing && ended == nil:
		return knowledge.Setback{Failure: found.Code, Pause: blocked, Excused: true}
	case job.Attempt > len(pauses) && !removal:
		return knowledge.Setback{Failure: found.Code, Final: true}
	}
	return knowledge.Setback{Failure: found.Code, Pause: pauses[min(job.Attempt, len(pauses))-1]}
}
