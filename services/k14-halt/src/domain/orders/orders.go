// Package orders is what people and K21 do with halts: order, confirm, release and see them (K14 LLD
// 3.2 to 3.4). It finds out whether they may, and gives the book of halts the command.
package orders

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Ledger is the book of halts that every node of K14 has. Its errors are halts.ErrNoMajority.
type Ledger interface {
	// Read gives the book as it is now to a function, which must neither keep nor change it.
	Read(ctx context.Context, read func(book *halts.Book)) error
	// Propose has a command carried out and returns what it has led to.
	Propose(ctx context.Context, command halts.Command) (halts.Outcome, error)
}

// Authority is K03: it decides about the person behind the call in the context. An error is a Refused
// if the call itself was refused; any other one means that there is no decision.
type Authority interface {
	Decide(ctx context.Context, question Question) (Verdict, error)
	// DecideAll decides about an action for many subjects. The verdict says nothing about a single one.
	DecideAll(ctx context.Context, action Action, subjects []Subject) ([]bool, Verdict, error)
}

// Signer signs releases with the keys that K18 has for them.
type Signer interface {
	// Sign returns the statement with its signatures (common.yaml, SignatureSet).
	Sign(ctx context.Context, statement []byte) (jsontext.Value, error)
}

// Service does what people and K21 want, if they may.
type Service struct {
	Ledger    Ledger
	Authority Authority
	Signer    Signer
	// Installation is the name that stands in signed releases.
	Installation string
	// Revoke says that K19 belongs to the installation, so that a halt has action tokens to revoke.
	Revoke bool
	// Minutes is how long a released halt is observed if the person does not say it, and
	// InstallationMinutes the same for a halt of the installation.
	Minutes, InstallationMinutes int
}

// Subject is what a halt covers.
type Subject struct {
	Scope  halts.Scope
	Target string
}

// subjectOf returns what a halt covers.
func subjectOf(halt *halts.Halt) Subject {
	return Subject{halt.Scope, halt.Target}
}

// Wish is an order in the words of whoever gives it.
type Wish struct {
	// Key tells a repeat from a new order of the same person.
	Key       string       `json:"-"`
	Scope     halts.Scope  `json:"scope"`
	Target    string       `json:"target,omitzero"`
	Effect    halts.Effect `json:"effect"`
	Reason    halts.Reason `json:"reason"`
	ReviewRef string       `json:"review_ref,omitzero"`
}

// Order halts something. The answer to a repeat is the halt as it is now.
func (s *Service) Order(ctx context.Context, call callctx.Call, wish Wish) (halts.Halt, error) {
	allow := s.mayOrder
	if call.Token == nil {
		allow = byRule
	}
	cause, err := allow(ctx, call, Question{ToOrder, Subject{wish.Scope, wish.Target}, false})
	if err != nil {
		return halts.Halt{}, err
	}
	content, err := json.Marshal(&wish)
	if err != nil {
		return halts.Halt{}, fmt.Errorf("encode the order: %w", err)
	}
	return s.propose(ctx, halts.Command{Order: &halts.Order{
		ID: wire.NewID(), Key: call.Caller + "/" + string(cause.Principal) + "/" + wish.Key,
		Content: wire.SHA256(content), Scope: wish.Scope, Target: wish.Target, Effect: wish.Effect,
		Reason: wish.Reason, ReviewRef: wish.ReviewRef, Revoke: s.Revoke, Cause: cause,
	}})
}

// Confirm is the consent of the second person to a halt of the installation, as they have seen it.
func (s *Service) Confirm(
	ctx context.Context, call callctx.Call, id wire.ID, revision int,
) (halts.Halt, error) {
	halt, err := s.reachable(ctx, call, id)
	if err != nil {
		return halts.Halt{}, err
	}
	cause, err := s.mayOrder(ctx, call, Question{ToOrder, subjectOf(&halt), true})
	if err != nil {
		return halts.Halt{}, err
	}
	return s.propose(ctx, halts.Command{Confirm: &halts.Confirm{Halt: id, Revision: revision, Cause: cause}})
}

// reachable returns a halt that a person wants to confirm or to release. K14's own halts are out of
// everybody's reach.
func (s *Service) reachable(ctx context.Context, call callctx.Call, id wire.ID) (halts.Halt, error) {
	if err := personal(call); err != nil {
		return halts.Halt{}, err
	}
	halt, err := s.find(ctx, id)
	if err == nil && halt.Scope == halts.System {
		err = halts.WrongState
	}
	return halt, err
}

// find returns a halt with its signed release.
func (s *Service) find(ctx context.Context, id wire.ID) (halts.Halt, error) {
	var halt halts.Halt
	known := false
	err := s.Ledger.Read(ctx, func(book *halts.Book) { halt, known = book.Halt(id) })
	if err == nil && !known {
		err = halts.Unknown
	}
	return halt, err
}

// propose has a command carried out and returns the halt it is about.
func (s *Service) propose(ctx context.Context, command halts.Command) (halts.Halt, error) {
	outcome, err := s.Ledger.Propose(ctx, command)
	switch {
	case err != nil:
		return halts.Halt{}, err
	case outcome.Fault != "":
		return halts.Halt{}, outcome.Fault
	}
	return unsigned(outcome.Halt), nil
}

// unsigned returns a halt without the signed statement, which is only for whoever asks for that one
// halt.
func unsigned(halt halts.Halt) halts.Halt {
	if halt.Release != nil {
		halt.Release.Statement = nil
	}
	return halt
}
