// The executor, and whom it asks (K11 LLD 4).

package execution

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

const (
	// lasting is how long it takes at the most from the use of the action token until the outcome is stored.
	lasting = 2 * time.Minute
	// settling is the part of it that is left for storing. By then nobody waits for the tool any more.
	settling = 15 * time.Second
	// Patience is enough for an event of a guardian to come when nothing is wrong.
	Patience = 5 * time.Second
)

// Order is what somebody asks to be carried out.
type Order struct {
	// Call says who asks, for whom, and with which step token.
	Call callctx.Call
	// Key tells a repeat of a request from a new one, and Content is the hash of what it says.
	Key     string
	Content wire.Hash

	Declaration wire.ID
	Parameters  []byte
	// Token is the action token as it came in.
	Token string
}

// Halts knows what is halted; halt.Follower does.
type Halts interface {
	CheckUse(call callctx.Call, uses ...halt.Use) *problem.Problem
}

// Tokens reads action tokens, and asks K19 to use them up.
type Tokens interface {
	// Read checks the signature of an action token and returns what it says. ErrToken means that it is none
	// of K19.
	Read(ctx context.Context, text string) (Pass, error)
	// Consume uses a token up for parameters with this hash. Only nil permits the action; after an error
	// nothing may be sent, whatever has become of the token.
	Consume(ctx context.Context, token wire.ID, params wire.Hash) error
	// Spent ends a token that has not been used, and reports whether it was, or may have been. After false
	// nobody can use it any more.
	Spent(ctx context.Context, token wire.ID) (bool, error)
}

// Receipts signs what K11 is about to send.
type Receipts interface {
	Sign(ctx context.Context, about Execution) (Receipt, error)
}

// Adapters reach the tools (K11 LLD 4.1).
type Adapters interface {
	// Check asks whether an action could be sent now, without any effect at the tool. What it gets has neither
	// a token nor a receipt, because the token is not used yet.
	Check(ctx context.Context, planned Shipment) error
	// Perform hands an action over. An error means that nothing has reached the tool. That there was no answer
	// is an outcome and no error.
	Perform(ctx context.Context, sent Shipment) (Outcome, error)
}

// Decisions proves that an action is denied after all; proofs.Proofs does.
type Decisions interface {
	Decided(ctx context.Context, denied declaration.Declaration) (decision, step wire.EvidenceRef, err error)
}

// Limits gives back what K16 holds for an action. When that fails, the reservation ends by itself.
type Limits interface {
	Release(ctx context.Context, reservation wire.ID)
}

// Records keeps executions beside their declarations.
type Records interface {
	// Declaration returns a declaration without the text of its token, or declaration.ErrUnknown.
	Declaration(ctx context.Context, id wire.ID) (declaration.Declaration, error)
	// Execution returns an execution, or declaration.ErrUnknown. When nobody knows its outcome, it has the reason
	// for which its guardian says that it was blocked, also when that came too late to change the outcome.
	Execution(ctx context.Context, id wire.ID) (Execution, error)
	// Parameters returns what a person has to see who finds out the outcome, or nothing when K11 has not kept it.
	Parameters(ctx context.Context, id wire.ID) (jsontext.Value, error)
	// Known returns the execution that somebody has asked for with a key before, and whether there is one.
	Known(ctx context.Context, caller, key string) (Execution, bool, error)
	// Begin stores that an action is about to be sent. Its declaration is executed from then on, and its
	// attempt waits for the outcome. declaration.ErrState means that the action is not allowed any more.
	Begin(ctx context.Context, begun Execution) error
	// Heard reports whether the guardian of an execution has said that it has blocked it (Block).
	Heard(ctx context.Context, begun Execution) (bool, error)
	// Settle stores the outcome and the end of the attempt; what K13, K16 and others have to know about it
	// goes with them. It returns what it has stored, which is another outcome when the guardian has said so
	// (Against). declaration.ErrOvertaken means that somebody else has settled the execution.
	Settle(ctx context.Context, settled Execution) (Execution, error)
	// Recant stores that an action is denied after all, with the end of its attempt. declaration.ErrState
	// means that it was not allowed any more.
	Recant(ctx context.Context, denied declaration.Declaration) error
	// Abandoned returns executions whose instance has stopped before their outcome was stored, oldest first.
	Abandoned(ctx context.Context, now time.Time) ([]Execution, error)
}

// Proofs brings what Settle has stored into the evidence chain.
type Proofs interface {
	// Settled returns the entries about the outcome of an execution as soon as the chain has them.
	Settled(ctx context.Context, id wire.ID) (outcome, step wire.EvidenceRef, err error)
}

// Executor carries out actions.
type Executor struct {
	Installation *installation.Installation
	Types        *actiontype.Catalogue
	Detector     *detect.Detector
	Tools        declaration.Tools
	Books        declaration.Books
	Halts        Halts
	Tokens       Tokens
	Receipts     Receipts
	Adapters     Adapters
	Decisions    Decisions
	Limits       Limits
	Records      Records
	Proofs       Proofs
	Log          *slog.Logger
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time
	// Hearing is how long K11 waits for the event of a guardian when the adapter says that it has blocked an
	// action; Patience when nothing is set.
	Hearing time.Duration
}

// Execute carries out an action that was allowed, and returns what became of it. After most errors nothing
// was sent and no token used up. The others come from storing or proving the outcome: then the same request
// gets it later, and nothing is sent again.
func (e *Executor) Execute(ctx context.Context, order Order) (Execution, error) {
	if token := order.Call.Token; token == nil || token.Step == nil {
		return Execution{}, fmt.Errorf("%w: the token names none", declaration.ErrStep)
	}
	if known, found, err := e.before(ctx, order); found || err != nil {
		return known, err
	}
	checked, err := e.check(ctx, order)
	if err == nil {
		err = e.Records.Begin(ctx, checked.execution)
	}
	if errors.Is(err, declaration.ErrState) {
		// The same request may have come twice at the same moment, and the other one has begun.
		if known, found, err := e.before(ctx, order); found || err != nil {
			return known, err
		}
	}
	if err != nil {
		return Execution{}, err
	}
	return e.carryOut(ctx, checked)
}

// before returns the answer that the same request has got before, and whether it was there.
func (e *Executor) before(ctx context.Context, order Order) (Execution, bool, error) {
	known, found, err := e.Records.Known(ctx, declaration.Requester(order.Call), order.Key)
	switch {
	case err != nil || !found:
		return Execution{}, false, err
	case known.Content != order.Content:
		return Execution{}, true, declaration.ErrOtherRequest
	case known.State == Sending:
		return Execution{}, true, ErrSending
	}
	known, err = e.proven(ctx, known)
	return known, true, err
}

// proven returns an execution with the entries that prove its outcome. Without them the outcome is no
// answer, but it is stored (I-03).
func (e *Executor) proven(ctx context.Context, settled Execution) (Execution, error) {
	if settled.Evidence != (wire.EvidenceRef{}) && settled.StepEvidence != (wire.EvidenceRef{}) {
		return settled, nil
	}
	var err error
	settled.Evidence, settled.StepEvidence, err = e.Proofs.Settled(ctx, settled.ID)
	if err != nil {
		return Execution{}, err
	}
	return settled, nil
}
