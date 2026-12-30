// Package consuming uses tokens up (K19 LLD 4). K11 asks for it right before it executes an action, and
// only a use that K13 has confirmed permits the execution.
package consuming

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

// proofType is the evidence type of every try to use a token.
const proofType = "h.token.consumed"

// Halts knows what is halted; halt.Follower does.
type Halts interface {
	// CheckUse returns nil when no halt covers the call or anything it uses.
	CheckUse(call callctx.Call, uses ...halt.Use) *problem.Problem
}

// Ledger keeps the tokens; postgres.Ledger does.
type Ledger interface {
	Find(ctx context.Context, id wire.ID) (ledger.Token, error)
	// Use uses a token up. The journal gets the entry about it in the same transaction.
	Use(ctx context.Context, id wire.ID, parameters wire.Hash) (ledger.Token, error)
}

// Journal has the entries about what the ledger has changed; journal.Journal does.
type Journal interface {
	// Settle returns nil as soon as K13 has confirmed every entry so far.
	Settle(ctx context.Context) error
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Consumer uses tokens up.
type Consumer struct {
	Halts   Halts
	Ledger  Ledger
	Journal Journal
	Proofs  Proofs
}

// RefusedError says why a token cannot be used. The entry in the evidence chain says it too.
type RefusedError struct {
	Cause    error
	Evidence wire.EvidenceRef
}

// Error implements error.
func (r *RefusedError) Error() string { return r.Cause.Error() }

// Unwrap returns the cause.
func (r *RefusedError) Unwrap() error { return r.Cause }

// Consume uses a token up for an action with these parameters. Only without an error the action may be
// executed. An error that is no RefusedError says nothing about the token: it can be used up all the same.
func (c *Consumer) Consume(
	ctx context.Context, call callctx.Call, id wire.ID, parameters wire.Hash,
) (ledger.Token, error) {
	token, err := c.Ledger.Find(ctx, id)
	if err == nil {
		if halted := c.Halts.CheckUse(call, token.Uses()...); halted != nil {
			return ledger.Token{}, halted
		}
		token, err = c.Ledger.Use(ctx, id, parameters)
	}
	if err != nil {
		return ledger.Token{}, c.refuse(ctx, id, err)
	}
	if err := c.Journal.Settle(ctx); err != nil {
		return ledger.Token{}, err
	}
	return token, nil
}

// refuse proves that a token was not used. An error that says nothing about the token stays as it is.
func (c *Consumer) refuse(ctx context.Context, id wire.ID, cause error) error {
	found := result(cause)
	if found == "" {
		return cause
	}
	proof, err := c.Proofs.Write(ctx, evidence.Entry{
		Type: proofType, Fields: map[string]string{"jti": string(id), "result": found},
	})
	if err != nil {
		return err
	}
	return &RefusedError{cause, proof}
}

// result returns what the entry says about a token that cannot be used, or nothing for any other error.
func result(cause error) string {
	switch {
	case errors.Is(cause, ledger.ErrMismatch):
		return "mismatch"
	case errors.Is(cause, ledger.ErrExpired):
		return "expired"
	case errors.Is(cause, ledger.ErrOver), errors.Is(cause, ledger.ErrUnknown):
		return "invalid"
	default:
		return ""
	}
}
