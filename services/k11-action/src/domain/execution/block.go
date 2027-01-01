// What a guardian says about an action it has stopped (K11 LLD 4).

package execution

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// Why a statement of a guardian does not change an outcome that is stored.
var (
	// ErrContradiction means that a tool has answered an action that its guardian says it has never sent.
	ErrContradiction = errors.New("a guardian says that it has not sent what its tool has answered")
	// ErrFollowed means that the second attempt of the step has begun, so the first one decides nothing more.
	ErrFollowed = errors.New("the second attempt of the step has begun")
)

// looking is the time between two looks for the statement of a guardian.
const looking = 100 * time.Millisecond

// Block is the statement of a guardian that it has stopped a request with an action token and has sent none
// with it to its tool. The token is used up there, so the guardian never will (k20.events.v1, nothing_sent).
type Block struct {
	Token    wire.ID
	Guardian string
	Reason   string
}

// about reports whether a guardian speaks for an execution. Only the one that got the request can say what
// it has done with it.
func (b Block) about(e Execution) bool {
	return e.Guardian != "" && b.Guardian == e.Guardian && b.Token == e.Declared.Token.ID
}

// byGuardian says that a guardian has resolved an execution (h.execution).
const byGuardian = "guardian"

// answered reports whether the outcome is what the tool has said. A guardian that has sent nothing contradicts
// it: the answer is wrong, or somebody reaches the tool past the guardian.
func (e Execution) answered() bool {
	refused := e.State == Failed || e.Doubted && e.Reason == declaration.TargetError
	return e.Receipt.Hash != "" && (e.State == Done || refused)
}

// isDenied reports whether a guardian has contradicted an answer of the tool, by what is stored instead of it.
func (e Execution) isDenied(stored Execution) bool {
	return e.answered() && (stored.Contradicted || stored.BlockReason != "")
}

// Against returns an outcome that is about to be stored as it is together with what a guardian has said.
func (e Execution) Against(said Block) Execution {
	switch {
	case !said.about(e), e.Receipt.Hash == "":
		// What K11 has not sent itself did not end at the guardian, whoever has shown the token there.
		return e
	case e.State == Done:
		// One of the two is wrong, so nobody knows, and somebody has to look before anything is sent again.
		e.Contradicted = true
		return e.lost(declaration.Internal)
	}
	return e.blocked(said)
}

// Beside is what the other attempt of a plan step means for an execution.
type Beside struct {
	// Followed says that the second attempt has begun, and MayHaveActed that the first one may have acted.
	Followed, MayHaveActed bool
}

// Resolved returns a stored execution as it is after its guardian has spoken. Only an outcome that nobody
// knows can change, and only as long as no second attempt has followed. That a second attempt was blocked says
// nothing about a first one that may have acted.
func (e Execution) Resolved(said Block, other Beside, at time.Time) (Execution, error) {
	switch {
	case !said.about(e):
		return e, nil
	case e.answered(), e.State == Unresolved && e.Contradicted:
		return e, ErrContradiction
	case e.State != Unresolved, e.Doubted, other.MayHaveActed:
		// That a doubted attempt has done nothing is known without the guardian.
		return e, nil
	case other.Followed:
		return e, ErrFollowed
	}
	e = e.blocked(said)
	e.ResolvedBy, e.Ended = byGuardian, at
	e.Evidence, e.StepEvidence = wire.EvidenceRef{}, wire.EvidenceRef{}
	return e, nil
}

// blocked returns the execution with the outcome that a guardian has stopped it. Nothing in the tool has an ID.
func (e Execution) blocked(said Block) Execution {
	e.State, e.Reason, e.BlockReason, e.Reference, e.Parameters = Blocked, "", said.Reason, "", nil
	return e
}

// awaitBlock waits for the event of a guardian after the adapter has said that it has stopped the action.
// The event has its own way, so it often comes a little later than the answer. If it does not come in time,
// nobody knows the outcome for now. An error of the database does not end the wait; the log has the first one.
func (j *job) awaitBlock(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(j.Hearing, Patience))
	defer cancel()
	end, _ := ctx.Deadline()
	for failed := false; ; {
		heard, err := j.Records.Heard(ctx, j.execution)
		if err != nil && ctx.Err() == nil && !failed {
			failed = true
			j.warn(ctx, "what a guardian has said cannot be read", err)
		}
		if heard && err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(looking):
		}
		// The end and the next look can come at the same moment, and then select takes either of them, perhaps
		// before the context knows of its end. Such a look could only fail.
		if ctx.Err() != nil || !time.Now().Before(end) {
			return
		}
	}
}
