// Telling K12 what has happened in the run of an answer (K05 LLD 4, K12 LLD 3.1).

package experience

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/later"
)

const (
	// unplanned is the task of a run without a plan.
	unplanned = "unplanned"
	// did is the origin of what K05 has done itself, and read that of content. Nobody learns from content (I-10).
	did  = "agent_action"
	read = "content_read"
)

// Records brings to K12 what has happened in the run of each answer. K12 takes the opinion of a person only
// about a run that it knows. No answer waits for that, and what K12 does not take at once is sent again as long
// as the token of the person is valid. The token is never stored.
type Records struct {
	memory *Memory
	line   *later.Line
}

// NewRecords returns the records for K12.
func NewRecords(memory *Memory, log *slog.Logger) *Records {
	return &Records{memory, later.New(temporary, func(run wire.ID, err error) {
		if errors.Is(err, later.ErrFull) {
			err = memory.catalogue.New("unavailable.overloaded", problem.WithCause(err))
		}
		log.Warn("K12 has no record of a run, so it takes no feedback about the answer",
			"run", run, "code", failures.Code(memory.catalogue, err), "error", err)
	})}
}

// temporary reports whether K12 can take something later that it has not taken now.
func temporary(err error) bool {
	known, is := problem.As(err)
	return is && (known.Class == problem.Halted || known.Class == problem.Unavailable) &&
		!known.HasReason("unavailable.not_built")
}

// Send sends the records until the unit ends.
func (r *Records) Send(ctx context.Context) error {
	r.line.Run(ctx)
	return nil
}

// Fault returns why records wait, or nil.
func (r *Records) Fault() error { return r.line.Fault() }

// record is RunRecord in the contract.
type record struct {
	Run   wire.ID   `json:"run"`
	Task  string    `json:"task"`
	Parts []part    `json:"parts"`
	Used  []wire.ID `json:"entries_used,omitempty"`
}

// part is SentPart in the contract.
type part struct {
	Origin   string           `json:"origin"`
	Kind     string           `json:"kind"`
	Code     string           `json:"code,omitzero"`
	Ref      string           `json:"ref,omitzero"`
	Object   wire.ID          `json:"object,omitzero"`
	Source   string           `json:"source,omitzero"`
	Evidence wire.EvidenceRef `json:"evidence,omitzero"`
}

// Record implements asking.Runs. The context has the token of the person.
func (r *Records) Record(ctx context.Context, result *asking.Result) {
	call, _ := callctx.From(ctx)
	call.Purpose, call.Deadline = learning, time.Time{}
	input := client.Input{
		Header: http.Header{"Idempotency-Key": {string(result.Answer.ID)}},
		Body: record{
			Run: result.Run, Task: cmp.Or(string(result.Task), unplanned), Parts: r.parts(result),
			Used: result.Preferences,
		},
	}
	r.line.Add(later.Job{
		Run: result.Run, Until: time.Unix(call.Token.Expires, 0),
		Do: func(ctx context.Context) error {
			ctx, cancel := callctx.With(ctx, call)
			defer cancel()
			_, err := r.memory.calls.Call(ctx, "recordRun", input, nil)
			return err
		},
	})
}

// parts returns how a run has ended and what was read in it: codes and references, never a text.
func (r *Records) parts(result *asking.Result) []part {
	ending := string(result.Answer.Outcome)
	if result.Answer.Abstention != "" {
		ending += "." + string(result.Answer.Abstention)
	}
	parts := []part{{Origin: did, Kind: "outcome", Code: ending}}
	if result.Cause != nil {
		parts = append(parts, part{
			Origin: did, Kind: "error", Code: failures.Code(r.memory.catalogue, result.Cause),
		})
	}
	for _, each := range result.Read {
		parts = append(parts, part{
			Origin: read, Kind: "passage", Ref: string(each.ID), Object: each.Original, Source: each.Source,
			Evidence: each.Evidence,
		})
	}
	return parts
}
