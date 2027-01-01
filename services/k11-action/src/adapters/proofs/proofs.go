// Package proofs writes what K11 is asked and what it decides into the evidence chain, before it takes
// effect (K11 LLD 3.1, I-03; contract k13.event-types.v1).
package proofs

import (
	"context"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// The types of entries about a declaration.
const (
	declared     = "h.declaration"
	decided      = "h.decision"
	attemptEnded = "t.step"
)

// refused is how an attempt ends whose declaration was denied.
const refused = "refused"

// Chain is the evidence chain; evidence.Writer is one.
type Chain interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
	WriteAll(ctx context.Context, entries []evidence.Entry) ([]wire.EvidenceRef, error)
}

// Proofs implements declaration.Proofs. The person and the agent of an entry come from the token of the call.
type Proofs struct {
	chain Chain
}

// New returns the proofs in a chain.
func New(chain Chain) *Proofs { return &Proofs{chain: chain} }

// Declared implements declaration.Proofs. A declaration that is decided again has one entry only.
func (p *Proofs) Declared(ctx context.Context, wish declaration.Declaration) error {
	_, err := p.chain.Write(ctx, evidence.Entry{
		Type: declared, Key: string(wish.ID) + "-declared",
		Fields: struct {
			Declaration wire.ID   `json:"declaration"`
			Action      string    `json:"action"`
			Tool        string    `json:"tool"`
			Target      string    `json:"target"`
			Parameters  wire.Hash `json:"params_hash,omitzero"`
			Delegation  wire.ID   `json:"delegation,omitzero"`
			Plan        wire.ID   `json:"plan"`
			Step        int       `json:"step"`
			Attempt     int       `json:"attempt"`
		}{
			wish.ID, wish.Action, reference(wish.Tool), wish.Target, wish.Params, wish.Delegation,
			wish.Attempt.Plan, wish.Attempt.Step, wish.Attempt.Number,
		},
	})
	return err
}

// Decided implements declaration.Proofs. Both entries of a denial are written or none is.
func (p *Proofs) Decided(
	ctx context.Context, about declaration.Declaration,
) (wire.EvidenceRef, wire.EvidenceRef, error) {
	made := about.Decision
	entries := []evidence.Entry{{
		Type: decided, Key: fmt.Sprintf("%s-%d-%s", about.ID, about.Round, made.Result),
		Fields: struct {
			Declaration wire.ID            `json:"declaration"`
			Result      rulebook.Result    `json:"result"`
			Step        declaration.Step   `json:"step,omitzero"`
			Reason      declaration.Reason `json:"reason,omitzero"`
			Referral    wire.ID            `json:"referral,omitzero"`
			Rules       []string           `json:"rules,omitempty"`
			Rulebook    string             `json:"rulebook_version,omitzero"`
			Facts       wire.Hash          `json:"facts_hash,omitzero"`
			Access      string             `json:"access,omitzero"`
			Limits      string             `json:"limits,omitzero"`
		}{
			about.ID, made.Result, made.Step, made.Reason, made.Referral, made.Rules, made.Rulebook, made.Facts,
			formOf(made.Access), formOf(made.Limits),
		},
	}}
	if made.Result == rulebook.Deny {
		entries = append(entries, end(about))
	}
	written, err := p.chain.WriteAll(ctx, entries)
	if err != nil {
		return wire.EvidenceRef{}, wire.EvidenceRef{}, err
	}
	if len(written) == 1 {
		return written[0], wire.EvidenceRef{}, nil
	}
	return written[0], written[1], nil
}

// formOf returns a reference to an entry as entries do, or nothing if there is none.
func formOf(entry wire.EvidenceRef) string {
	if entry == (wire.EvidenceRef{}) {
		return ""
	}
	return entry.Form()
}

// end says that the attempt of a denied declaration is over and that nothing was done.
func end(about declaration.Declaration) evidence.Entry {
	return evidence.Entry{
		Type: attemptEnded, Key: fmt.Sprintf("%s-%d-end", about.ID, about.Round),
		Fields: struct {
			Plan      wire.ID `json:"plan"`
			Step      int     `json:"step"`
			Attempt   int     `json:"attempt"`
			StepToken wire.ID `json:"jti"`
			Result    string  `json:"result"`
			Reason    string  `json:"reason"`
		}{
			about.Attempt.Plan, about.Attempt.Step, about.Attempt.Number, about.StepToken,
			refused, declaration.NotExecuted,
		},
	}
}

// reference names a tool as entries do: there an "@" stands only before a number or a hash, and the version
// of a tool is neither.
func reference(tool string) string { return strings.Replace(tool, "@", ":", 1) }
