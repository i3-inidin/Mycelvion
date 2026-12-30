// Refusals in the evidence chain: the caller learns only the class of an error, so its reason must be
// recorded before the answer leaves (interface catalogue 5).

package server

import (
	"context"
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
