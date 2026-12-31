// Refusals: the caller learns only the class of an error, so its reason must be recorded in the
// evidence chain before the answer leaves (interface catalogue 5). Then it gets the form its
// operation has for errors.

package server

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Refusal is a call that ended without its result.
type Refusal struct {
	Operation string
	Caller    string
	// Code is the code the caller gets, Origin that of the first cause in another component.
	Code   string
	Origin string
}

// Recorder writes a refusal into the evidence chain. The context carries the refused call. An error
// is a problem of the component's own catalogue, normally halted.evidence.
type Recorder interface {
	Refused(ctx context.Context, refusal Refusal) (wire.EvidenceRef, error)
}

// Form turns an error into the answer that the standard of an operation wants, such as OAuth. It
// returns nil for an error that is sent as a problem. The answer may say less than the problem, but
// never more, except for the run of the problem, which is a reference for support.
type Form func(failure *problem.Problem) *Answer

// failure returns the problem for an error of a handler.
func (s *Server) failure(ctx context.Context, err error) *problem.Problem {
	if ctx.Err() != nil && errors.Is(err, context.DeadlineExceeded) {
		return s.settings.Catalogue.New("unavailable.deadline", problem.WithCause(err))
	}
	if _, known := problem.As(err); !known && errors.Is(err, errBody) {
		return s.settings.Catalogue.New("invalid.request", problem.WithDetail(err.Error()), problem.WithCause(err))
	}
	return s.settings.Catalogue.From(err)
}

// left reports whether a handler failed only because its caller did not wait for the answer. That is
// no fault and no refusal, and nobody is there to get an answer. A call that was refused before the
// caller left stays refused.
func left(ctx context.Context, failure *problem.Problem) bool {
	return failure != nil && errors.Is(ctx.Err(), context.Canceled) && errors.Is(failure, context.Canceled)
}

// ending returns the problem for the error of a stream. When a halt ended the stream, that is the
// reason, whatever the work made of the end.
func (s *Server) ending(ctx context.Context, err error) *problem.Problem {
	failure := s.failure(ctx, err)
	if halt, halted := problem.As(context.Cause(ctx)); halted && failure.Code != halt.Code {
		return halt
	}
	return failure
}

// recordRefusal records the reason of a failure when its code asks for it and no entry of the
// handler holds it yet. If the entry cannot be written, the component halts instead of refusing
// without a trace (I-03).
func (s *Server) recordRefusal(ctx context.Context, record *Record, failure *problem.Problem) *problem.Problem {
	entry, _ := s.settings.Catalogue.Entry(failure.Code)
	if s.settings.Recorder == nil || !entry.Evidence || failure.Evidence != nil || record.call.Run == "" {
		return failure
	}
	// The entry is needed even when the caller has no time left; the writer has its own limit.
	call := record.call
	call.Deadline = time.Time{}
	ctx, cancel := callctx.With(context.WithoutCancel(ctx), call)
	defer cancel()
	refusal := Refusal{Operation: record.Operation, Caller: record.Caller, Code: failure.Code}
	if failure.Origin != nil {
		refusal.Origin = failure.Origin.Code
	}
	evidence, err := s.settings.Recorder.Refused(ctx, refusal)
	if err != nil {
		s.settings.Log.Error("refusal without evidence", "operation", record.Operation, "run", record.Run,
			"code", failure.Code, "error", failure.Error())
		return s.settings.Catalogue.From(err)
	}
	failure.Evidence = &evidence
	return failure
}

// inOwnForm returns an error in the form of its operation, or nil when it is sent as a problem. A
// form that breaks the contract is a defect of the component; the caller gets the problem then.
func (s *Server) inOwnForm(record Record, failure *problem.Problem) *Answer {
	if record.form == nil {
		return nil
	}
	named := *failure
	named.Run = wire.ID(record.Run)
	answer := record.form(&named)
	if answer == nil {
		return nil
	}
	if err := answer.prepare(record.operation); err != nil {
		s.settings.Log.Error("error in a form outside the contract", "operation", record.Operation,
			"run", record.Run, "error", err)
		return nil
	}
	return answer
}
