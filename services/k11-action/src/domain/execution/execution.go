// Package execution carries out the actions that K11 has allowed (K11 LLD 4). Everything is checked before
// the action token is used up, so a request that is wrong costs nothing. From then on the action leaves K11
// once at the most, and what became of it is written down, whatever that is: an answer that was lost is
// Unresolved, and never anything better.
package execution

import (
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// Why nothing was carried out. What the declaration does not allow has an error in its package, and what
// another component could not answer has one of its own.
var (
	// ErrToken means that the action token is not the one for this action, this agent and this key.
	ErrToken = errors.New("the action token is not the one for this action")
	// ErrSending means that the action is on its way, and that its outcome is not there yet.
	ErrSending = errors.New("the action is being sent")
)

// State is where an execution is.
type State string

// The states of an execution. Sending is none of k11.action.v1: whoever looks from outside sees an outcome
// that nobody knows yet.
const (
	Sending    State = "sending"
	Done       State = "done"
	Failed     State = "failed"
	Blocked    State = "blocked"
	Unresolved State = "unresolved"
)

// Execution is an action on its way to its tool, and what became of it.
type Execution struct {
	ID wire.ID
	// Declared is the declaration that allows the action.
	Declared declaration.Declaration
	// Caller and Key name the request, and Content is the hash of what it says.
	Caller  string
	Key     string
	Content wire.Hash

	State State
	// Reason says more about Failed and Unresolved, as t.step does.
	Reason string
	// Guardian is the one that the action was sent to, if there is one, and BlockReason why it has stopped it.
	Guardian    string
	BlockReason string
	// Contradicted says that the tool has confirmed what the guardian has never sent (Against).
	Contradicted bool
	// Doubted says that this attempt has done nothing, but that the first one of the step may have (Following).
	Doubted bool
	// ResolvedBy is who has found out an outcome that nobody knew, as h.execution says it.
	ResolvedBy string
	Guarantee  installation.Guarantee
	Started    time.Time
	// Until says when the instance that sends the action has stopped at the latest.
	Until time.Time
	// Ended is when the outcome was known, or known to be lost.
	Ended time.Time

	// Rulebook names the rules that did not forbid what was sent, and Sent is the hash of all of it.
	Rulebook string
	Sent     wire.Hash
	// Receipt is missing when nothing was sent.
	Receipt Receipt
	// Reference is the ID in the tool, and Status the code of its protocol.
	Reference string
	Status    string
	// Parameters are there only as long as a person may have to find out what became of the action.
	Parameters jsontext.Value

	// Evidence is the entry about the outcome, and StepEvidence the one that ends the attempt. Both are
	// missing until the evidence chain has taken them.
	Evidence     wire.EvidenceRef
	StepEvidence wire.EvidenceRef
}

// Receipt is the signed statement about what K11 has sent (contract k11.receipt.v1).
type Receipt struct {
	Signed jose.SignatureSet
	// Hash is that of the statement without its signatures.
	Hash wire.Hash
}

// End returns how the attempt of the plan step ends with the execution (K11 LLD 3.5). Where tool and guardian
// contradict each other, a second attempt would hide it, so it has to wait for somebody who looks. Nothing
// follows a second attempt.
func (e Execution) End() declaration.End {
	return declaration.End{
		Result: declaration.Result(e.State), Reason: e.Reason,
		Action: e.Declared.Action, Tool: e.Declared.Tool, Params: e.Declared.Params,
		Repeatable: e.State == Unresolved && e.Guarantee == installation.Idempotent && !e.Contradicted &&
			e.Declared.Attempt.Number == 1,
	}
}

// Counts reports whether the action uses up its room in the limits of K16. One that may have taken place
// does, but the second attempt does not count for the first one, which has counted already.
func (e Execution) Counts() bool { return e.State == Done || e.State == Unresolved && !e.Doubted }

// Following returns the outcome of a second attempt when the first one may have acted. The tool takes both for
// one action, so as long as nobody knows what the first one did, nobody knows it of the action, although this
// attempt has done nothing. Reason and BlockReason still say what became of it.
func (e Execution) Following() Execution {
	if e.State == Failed || e.State == Blocked {
		e.State, e.Doubted = Unresolved, true
	}
	return e
}

// unsent returns the execution with the outcome that nothing has reached the tool.
func (e Execution) unsent(reason string) Execution {
	e.State, e.Reason, e.Receipt, e.Parameters = Failed, reason, Receipt{}, nil
	return e
}

// lost returns the execution with the outcome that nobody knows it.
func (e Execution) lost(reason string) Execution {
	e.State, e.Reason = Unresolved, reason
	return e
}

// became returns the execution with what the adapter says about it. That a guardian has blocked the action
// is only a claim as long as K20 has not said so itself (Against): whoever sits between K11 and the tool could
// make it up to hide an action that took place.
func (e Execution) became(said Outcome) Execution {
	e.Reference, e.Status = said.Reference, said.Status
	switch said.State {
	case Done:
		e.State, e.Parameters = Done, nil
	case Failed:
		e.State, e.Reason, e.Parameters = Failed, declaration.TargetError, nil
	default:
		return e.lost(declaration.Timeout)
	}
	return e
}
