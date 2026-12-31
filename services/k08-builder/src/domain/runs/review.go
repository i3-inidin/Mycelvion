// What people decide about cases that K08 cannot decide (K08 LLD 4.4).

package runs

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

// CaseOf is a case in a run.
type CaseOf struct {
	Run  wire.ID
	Case string
}

// Decision is what a person says about an open case (ReviewNew in the contract).
type Decision struct {
	Result CaseResult `json:"decision"`
	Reason string     `json:"reason"`
}

// Decided is a decision with who has made it, and when (ReviewDecision in the contract).
type Decided struct {
	Decision

	By wire.Pseudonym `json:"by"`
	At wire.Timestamp `json:"at"`
}

// Decide keeps what a person who may manage the entry says about an open case. After the last decision, or as
// soon as the run cannot pass any more, the run gets its verdict.
func (r *Runs) Decide(ctx context.Context, book Book, by entries.Person, of CaseOf, said Decision) (Run, error) {
	run, err := r.managed(ctx, book, of.Run)
	if err != nil {
		return Run{}, err
	}
	// Nobody may see what the agent did in a hidden case, so nobody can decide it.
	if run.Plan.Shown(of.Case) == nil {
		return Run{}, refusal.Unknown()
	}
	if run.State != Review {
		return Run{}, refusal.New(refusal.WrongState, "the test run waits for nobody")
	}
	about := run.Report.about(of.Case)
	if about == nil || about.Result != CaseOpen {
		return Run{}, refusal.New(refusal.WrongState, "the case waits for nobody")
	}
	about.Result, about.Review = said.Result, &Decided{Decision: said, By: by.ID, At: wire.Now()}
	run.Report.Score = run.Report.points(false)
	run.State = run.Report.verdict()
	return run.settle(ctx, book)
}
