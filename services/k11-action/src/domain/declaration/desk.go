// The desk where declarations are decided, and whom it asks (K11 LLD 3.1).

package declaration

import (
	"context"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// Tools knows which tools K04 has admitted.
type Tools interface {
	Admission(ctx context.Context, tool, version string, area wire.Area) (installation.Admission, error)
}

// Catalogues has the purposes and data classes of K03; catalogue.Follower does.
type Catalogues interface {
	Catalogue() (*catalogue.Catalogue, error)
}

// Rights asks K03; decision.Client does.
type Rights interface {
	Decide(ctx context.Context, question decision.Question) (decision.Decision, error)
}

// Needs is what an action takes from the limits of K16.
type Needs struct {
	Quantities map[string]int64
	Recipients []string
	Target     string
	Tool       string
}

// Room is the answer of K16.
type Room struct {
	// Reservation holds the room for an action. It is empty when there is too little.
	Reservation wire.ID
	// Short are the limits with too little room.
	Short []string
	// Evidence is the entry of K16 about its answer.
	Evidence wire.EvidenceRef
}

// Limits asks K16.
type Limits interface {
	// Reserve takes room for an action. That there is too little is an answer and no error.
	Reserve(ctx context.Context, needs Needs) (Room, error)
	// Release gives the room back. When that fails, the reservation ends by itself.
	Release(ctx context.Context, reservation wire.ID)
}

// Books has the rules in force.
type Books interface {
	InForce(ctx context.Context, area wire.Area) (*rulebook.Book, error)
}

// Order is what K19 needs for the token of a declaration.
type Order struct {
	Call        callctx.Call
	Declaration Declaration
	Mode        string
	Lifetime    time.Duration
	Question    decision.Question
	Access      decision.Decision
}

// Tokens asks K19.
type Tokens interface {
	// Issue signs the decision and gets the action token for it. ErrDenied means that K03 says no by now, with
	// its entry in a DeniedError, and ErrStepUsed that the attempt had its token.
	Issue(ctx context.Context, order Order) (Token, error)
	// Revoke ends a token, and reports whether it had been used before.
	Revoke(ctx context.Context, token wire.ID) (used bool, err error)
}

// Proofs writes into the evidence chain. What it cannot write does not take effect (I-03).
type Proofs interface {
	Declared(ctx context.Context, declared Declaration) error
	// Decided writes the decision, and with a denial the end of the attempt. It returns both entries.
	Decided(ctx context.Context, decided Declaration) (decision, step wire.EvidenceRef, err error)
}

// Records keeps declarations, attempts and referrals.
type Records interface {
	// Begin stores a declaration that somebody begins to decide, as Admit says. What it returns has to be
	// decided only in the state Open.
	Begin(ctx context.Context, wish Declaration) (Declaration, error)
	// Stop notes that nobody is deciding the declaration any more. It stays open.
	Stop(ctx context.Context, left Declaration) error
	// End stores a decision, with a referral that is new and with the end of an attempt that was denied. A
	// confirmation that an Allow rests on is used up. ErrOvertaken means that the decision came too late
	// and does not count.
	End(ctx context.Context, decided Declaration, opened *referral.Referral) error
	// Withdraw stores that a declaration was taken back, if it still is as the caller has seen it; otherwise
	// it returns ErrOvertaken. A referral that nobody else waits for ends with it.
	Withdraw(ctx context.Context, left Declaration) error
	// Declaration returns a declaration without the text of its token, or ErrUnknown.
	Declaration(ctx context.Context, id wire.ID) (Declaration, error)
	// Earlier returns what came to nothing in a run before a declaration, oldest first.
	Earlier(ctx context.Context, before Declaration) ([]rulebook.Past, error)
	// Referrals returns the referrals about exactly this action that wait or can still be used, the newest
	// first.
	Referrals(ctx context.Context, bound referral.Bound) ([]referral.Referral, error)
}

// Desk decides about declarations.
type Desk struct {
	Installation *installation.Installation
	Types        *actiontype.Catalogue
	Detector     *detect.Detector
	Tools        Tools
	Catalogues   Catalogues
	Rights       Rights
	Limits       Limits
	Books        Books
	Adapters     Adapters
	Tokens       Tokens
	Proofs       Proofs
	Records      Records
	Log          *slog.Logger
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time
}

// Declare decides about a declaration. An error means that nothing is decided: the attempt stays open,
// and the agent can declare again.
func (d *Desk) Declare(ctx context.Context, wish Wish) (Declaration, error) {
	ctx, cancel := inTime(ctx)
	defer cancel()
	begun, err := d.begin(ctx, wish)
	if err != nil {
		return Declaration{}, err
	}
	found, err := d.Records.Begin(ctx, begun.declaration)
	if err != nil {
		return Declaration{}, late(ctx, err)
	}
	begun.declaration = found
	if found.State != Open {
		return found.At(d.Now()), nil
	}
	if err := begun.decide(ctx); err != nil {
		d.stop(ctx, begun.declaration)
		return Declaration{}, late(ctx, err)
	}
	return begun.declaration, nil
}

// Find returns a declaration to one of those it belongs to. Everybody else gets ErrUnknown.
func (d *Desk) Find(ctx context.Context, id wire.ID, token *callctx.Token) (Declaration, error) {
	found, err := d.Records.Declaration(ctx, id)
	if err != nil {
		return Declaration{}, err
	}
	if !found.Belongs(token) {
		return Declaration{}, ErrUnknown
	}
	return found.At(d.Now()), nil
}

// stop lets go of a declaration that could not be decided, so that the agent can declare again at once.
func (d *Desk) stop(ctx context.Context, left Declaration) {
	ctx, cancel := afterwards(ctx)
	defer cancel()
	if left.Reservation != "" {
		d.Limits.Release(ctx, left.Reservation)
	}
	if err := d.Records.Stop(ctx, left); err != nil {
		d.Log.WarnContext(ctx, "an undecided declaration is blocked until its time is over",
			"run", left.Run, "error", err)
	}
}

// afterwards returns a context for letting go of a decision that has failed.
func afterwards(ctx context.Context) (context.Context, context.CancelFunc) {
	return ownAccount(ctx, time.Now().Add(finishing))
}

// storing returns a context for what the evidence chain says already. It lasts until somebody else may begin.
func storing(ctx context.Context) (context.Context, context.CancelFunc) {
	end, _ := ctx.Deadline()
	return ownAccount(ctx, end.Add(finishing))
}

// ownAccount returns a context for what has to be done even when the caller has gone or its time is over.
func ownAccount(ctx context.Context, end time.Time) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Token, call.Deadline = nil, end
	return callctx.With(context.WithoutCancel(ctx), call)
}
