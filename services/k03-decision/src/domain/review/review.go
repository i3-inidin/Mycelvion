// Package review shows decisions that were made before, as the evidence chain has them (K03 LLD 10.1): to
// reviewers, and to the person whose rights were asked for.
package review

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

var (
	// ErrDenied means that the person may not see the evidence of their area.
	ErrDenied = errors.New("the rules do not let the person read the evidence of the area")
	// ErrUnknown means that there is no such decision in the run, or not in the area of the person.
	ErrUnknown = errors.New("no such decision in the run")
)

// Past is a decision about one resource as its entry in the evidence chain has it.
type Past struct {
	decision.Finding

	ID   wire.ID
	Time wire.Timestamp
	// Area, Principal and Actor are those of the token with which K03 was asked.
	Area      wire.Area
	Principal wire.Pseudonym
	Actor     wire.Pseudonym
	Action    string
	// Resource is a reference, <type>/<ID>.
	Resource      string
	PolicyVersion string
	Evidence      wire.EvidenceRef
}

// Chain finds decisions in the evidence chain. An error is a halt.
type Chain interface {
	// OfRun gives take the decisions of a run about single resources, in their order and from a place in
	// the chain on, until it returns false.
	OfRun(ctx context.Context, run wire.ID, from uint64, take func(past Past) bool) error
}

// Decider answers questions to K03; decision.Engine does.
type Decider interface {
	Decide(ctx context.Context, call callctx.Call, question decision.Question) (decision.Decision, error)
}

// Reviews shows decisions to people. Both fields are needed.
type Reviews struct {
	Chain   Chain
	Decider Decider
}

// List returns the decisions of a run in the area of a reviewer, from a place in the chain on and not
// more than the limit.
func (r *Reviews) List(
	ctx context.Context, call callctx.Call, run wire.ID, from uint64, limit int,
) ([]Past, error) {
	if err := r.mayAudit(ctx, call); err != nil {
		return nil, err
	}
	var found []Past
	err := r.Chain.OfRun(ctx, run, from, func(past Past) bool {
		if past.Area == call.Token.Area {
			found = append(found, past)
		}
		return len(found) < limit
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Explain returns a decision of a run with the outcome of every step. People see the decisions about
// their own requests without any right. Whether a decision exists is only said to somebody who may see it.
func (r *Reviews) Explain(ctx context.Context, call callctx.Call, run, id wire.ID) (*Explanation, error) {
	var found *Past
	err := r.Chain.OfRun(ctx, run, 0, func(past Past) bool {
		if past.ID == id && past.Area == call.Token.Area {
			found = &past
		}
		return found == nil
	})
	if err != nil {
		return nil, err
	}
	if found == nil || !found.concerns(call.Token) {
		if err := r.mayAudit(ctx, call); err != nil {
			return nil, err
		}
	}
	if found == nil {
		return nil, ErrUnknown
	}
	return explain(*found), nil
}

// concerns reports whether the person behind a token is the one whose rights were asked for. An agent of
// theirs is not: agents never learn reasons (K03 LLD 3.4).
func (p *Past) concerns(token *callctx.Token) bool {
	return token.Actor == nil && token.Subject.IsPerson() && token.Subject == p.Principal
}

// mayAudit returns ErrDenied when the rules do not let the person read the evidence of their area.
func (r *Reviews) mayAudit(ctx context.Context, call callctx.Call) error {
	area := string(call.Token.Area)
	made, err := r.Decider.Decide(ctx, call, decision.Question{
		Action: "audit.read", Resources: []decision.Resource{{
			Type: "AuditScope", ID: area, Attributes: map[string]any{"area": area},
		}},
	})
	if err != nil {
		return err
	}
	if !made.Findings[0].Allowed {
		return ErrDenied
	}
	return nil
}
