// Package issuing brings together who has to agree to an action token (K19 LLD 3): K11 with its signed
// decision, K03, K16, the ledger, K13 and K18. The order is such that a step that fails leaves nothing
// behind that anybody could use, and that no token gets out without its proof.
package issuing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

// proofType is the evidence type of a token that may get out.
const proofType = "h.token.issued"

var (
	// ErrReservation means that the reservation behind a decision is not open, or not one of the person.
	ErrReservation = errors.New("the reservation is not open")
	// ErrRetry means that a second attempt does not name the first one, or a first one names another.
	ErrRetry = errors.New("retry_of belongs to the second attempt of a plan step, and only to that")
)

// Keys has the keys with which other components sign; keys.Service does.
type Keys interface {
	KeySet(ctx context.Context, purpose string) (jose.KeySet, error)
}

// Halts knows what is halted; halt.Follower does.
type Halts interface {
	// CheckUse returns nil when no halt covers the call or anything it uses.
	CheckUse(call callctx.Call, uses ...halt.Use) *problem.Problem
}

// Rights asks K03 for the person behind the call; decision.Client does.
type Rights interface {
	// Require returns nil only when the action is allowed.
	Require(ctx context.Context, question decision.Question) error
}

// Reservations asks K16 for the person behind the call.
type Reservations interface {
	// Held returns until when a reservation is open, or ErrReservation.
	Held(ctx context.Context, id wire.ID) (time.Time, error)
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Signer signs with the key of K19 for action tokens.
type Signer interface {
	// Sign returns the token with these claims, and the key it was signed with.
	Sign(ctx context.Context, claims []byte) (signed, key string, err error)
}

// Ledger keeps the tokens; postgres.Ledger does.
type Ledger interface {
	Position(ctx context.Context) (ledger.Position, error)
	Reserve(ctx context.Context, wish ledger.Token) (ledger.Token, error)
	Leave(ctx context.Context, id wire.ID, key string) (ledger.Token, error)
}

// Issuer issues tokens.
type Issuer struct {
	// Name is the issuer that the tokens name.
	Name string
	// Now is the clock.
	Now func() time.Time

	Keys         Keys
	Halts        Halts
	Rights       Rights
	Reservations Reservations
	Ledger       Ledger
	Proofs       Proofs
	Signer       Signer
}

// Request is what K11 asks for.
type Request struct {
	// Name is a hash of the idempotency key and of who used it, Content one of everything it says.
	Name, Content wire.Hash
	// Decision is the text that K11 has signed, and Question what it has asked K03 for it.
	Decision string
	Question decision.Question
	// Runtime is the thumbprint of the key of the agent's runtime.
	Runtime string
	// RetryOf is the entry of the first attempt, for the second one.
	RetryOf *wire.EvidenceRef
}

// Issued is a token that gets out.
type Issued struct {
	Token    string
	Claims   tokens.Claims
	Evidence wire.EvidenceRef
}

// Issue returns the token for the plan step that the access token of the call names. The same request
// gets the same token once more, signed anew.
func (i *Issuer) Issue(ctx context.Context, call callctx.Call, request Request) (Issued, error) {
	// Whatever is revoked from here on reaches this request, even before its token exists.
	at, err := i.Ledger.Position(ctx)
	if err != nil {
		return Issued{}, err
	}
	decided, err := i.examine(ctx, call, request)
	if err != nil {
		return Issued{}, err
	}
	if err := i.Rights.Require(ctx, request.Question); err != nil {
		return Issued{}, err
	}
	held, err := i.Reservations.Held(ctx, decided.Reservation)
	if err != nil {
		return Issued{}, err
	}
	claims, err := tokens.New(tokens.Grounds{
		Issuer: i.Name, Epoch: at.Epoch, Token: call.Token, Decision: decided, Runtime: request.Runtime,
		RetryOf: request.RetryOf, Reserved: held,
	}, i.Now())
	if err != nil {
		return Issued{}, err
	}
	kept, err := i.Ledger.Reserve(ctx, wish(call, at, claims, request))
	if err != nil {
		return Issued{}, err
	}
	return i.release(ctx, call, decided.Declaration, kept)
}

// examine returns the decision of K11 if it counts for this call and nothing it needs is halted.
func (i *Issuer) examine(ctx context.Context, call callctx.Call, request Request) (decisions.Decision, error) {
	keys, err := i.Keys.KeySet(ctx, decisions.Purpose)
	if err != nil {
		return decisions.Decision{}, err
	}
	decided, err := decisions.Read(request.Decision, keys, i.Now())
	if err != nil {
		return decisions.Decision{}, err
	}
	if err := decided.CheckCall(call); err != nil {
		return decisions.Decision{}, err
	}
	if err := decided.CheckQuestion(request.Question); err != nil {
		return decisions.Decision{}, err
	}
	if again := decided.Step.Attempt > 1; again != (request.RetryOf != nil) {
		return decisions.Decision{}, ErrRetry
	}
	// A halt names a tool without its version and covers all of them (K14 LLD 2).
	tool, _, _ := strings.Cut(decided.Tool, "@")
	halted := i.Halts.CheckUse(call, halt.Use{Scope: halt.ActionType, Target: decided.Action},
		halt.Use{Scope: halt.Tool, Target: tool})
	if halted != nil {
		return decisions.Decision{}, halted
	}
	return decided, nil
}

// wish returns the token as the ledger gets to see it.
func wish(call callctx.Call, at ledger.Position, claims tokens.Claims, request Request) ledger.Token {
	signedIn := call.Token.IssuedAt
	if call.Token.AuthTime != 0 {
		signedIn = min(signedIn, call.Token.AuthTime)
	}
	return ledger.Token{
		Basis: revocations.Basis{
			Seen: at.Number, Authorized: time.Unix(call.Token.IssuedAt, 0), SignedIn: time.Unix(signedIn, 0),
		},
		Claims: claims, Request: request.Name, Content: request.Content, Run: call.Run, State: ledger.Reserved,
		Reaches: claims.Reaches(call.Run, call.Token.Instructor),
	}
}

// release proves a token, has it signed and lets it out. Until the last step it has no effect: when a
// step fails, the token waits in the ledger until the request comes again, a later decision takes its
// place, or it expires.
func (i *Issuer) release(
	ctx context.Context, call callctx.Call, declaration wire.ID, kept ledger.Token,
) (Issued, error) {
	if err := kept.Claims.CheckTime(i.Now()); err != nil {
		return Issued{}, err
	}
	content, err := kept.Claims.Payload()
	if err != nil {
		return Issued{}, err
	}
	proof, err := i.prove(ctx, call, declaration, kept)
	if err != nil {
		return Issued{}, err
	}
	signed, key, err := i.Signer.Sign(ctx, content)
	if err != nil {
		return Issued{}, fmt.Errorf("sign token %s: %w", kept.Claims.ID, err)
	}
	if halted := i.Halts.CheckUse(call, kept.Signed(key).Uses()...); halted != nil {
		return Issued{}, halted
	}
	gone, err := i.Ledger.Leave(ctx, kept.Claims.ID, key)
	if err != nil {
		return Issued{}, err
	}
	return Issued{Token: signed, Claims: gone.Claims, Evidence: proof}, nil
}

// prove writes the entry about a token. The token is its key, and its run is that of the first try, so a
// request that comes again finds the entry of that try, whatever run it belongs to itself.
func (i *Issuer) prove(
	ctx context.Context, call callctx.Call, declaration wire.ID, kept ledger.Token,
) (wire.EvidenceRef, error) {
	call.Run = kept.Run
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	return i.Proofs.Write(ctx, evidence.Entry{
		Type: proofType, Key: string(kept.Claims.ID), Fields: describe(declaration, kept.Claims),
	})
}

// describe returns the fields of the entry about a token.
func describe(declaration wire.ID, claims tokens.Claims) map[string]any {
	behind := []wire.ID{claims.Decisions.Access, claims.Decisions.Reservation, claims.Decisions.Gateway}
	if claims.Decisions.Approval != nil {
		behind = append(behind, *claims.Decisions.Approval)
	}
	return map[string]any{
		"jti": claims.ID, "declaration": declaration, "action": claims.Action, "params_hash": claims.Parameters,
		"decisions": behind, "epoch": claims.Epoch, "expires": wire.At(claims.End()),
		"plan": claims.Step.Plan, "step": claims.Step.Number, "attempt": claims.Step.Attempt,
	}
}
