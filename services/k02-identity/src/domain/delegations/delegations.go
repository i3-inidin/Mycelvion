// Who sees which delegations, and what the rules work with.

package delegations

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// Filter says which delegations somebody wants to see.
type Filter struct {
	Area wire.Area
	// Delegator and Agent are empty for those of everybody and to every agent.
	Delegator, Agent wire.Pseudonym
	// Open leaves out what has ended.
	Open bool
	// Reader gets the words of the reason in what they have delegated themselves.
	Reader wire.Pseudonym
	// Concerned leaves only what the reader has delegated, or lets an agent do for which the reader answers.
	Concerned bool
	// After is the last delegation of the page before.
	After wire.ID
	Limit int
}

// Records are the delegations for reading.
type Records interface {
	// Delegation returns nil when there is none. The words of the reason are only there when the reader is
	// the delegator. While their key is halted, the delegation says that they are withheld.
	Delegation(ctx context.Context, id wire.ID, reader wire.Pseudonym) (*Delegation, error)
	// Delegations returns what a filter lets through, in the order of their identifiers.
	Delegations(ctx context.Context, filter Filter) ([]Delegation, error)
	// Hidden says whether there is something that a filter would leave out if it let through only what
	// concerns its reader.
	Hidden(ctx context.Context, filter Filter) (bool, error)
}

// Proof is a sign-in of a person, and the IDM at which it was.
type Proof struct {
	SignIn

	Issuer string
}

// Book is what one change sees and writes. Everything in it takes effect together, and only when it is in
// the evidence chain.
type Book interface {
	agents.Book
	// Receiver returns an agent that stays as it is until this change has ended, or nil.
	Receiver(ctx context.Context, agent wire.Pseudonym) (*agents.Definition, error)
	// SignedIn returns the sign-in of a person at a time, or nil when it is longer ago than an age, or its
	// session has ended.
	SignedIn(ctx context.Context, person wire.Pseudonym, at time.Time, age time.Duration) (*Proof, error)
	// Delegate keeps a new delegation, proves and announces it, and returns it with its proof.
	Delegate(ctx context.Context, made Delegation) (Delegation, error)
	// Revoke ends a delegation, proves and announces that. One that has ended already stays as it is.
	Revoke(ctx context.Context, id wire.ID, why End) error
}

// Delegations applies the rules.
type Delegations struct {
	access  agents.Access
	agents  agents.Records
	records Records
	rules   agents.AreaRules
	// telling has the issuers of the IDMs that say who has left.
	telling map[string]bool
}

// New returns the delegations of an installation.
func New(
	access agents.Access, known agents.Records, records Records, rules agents.AreaRules, telling map[string]bool,
) *Delegations {
	return &Delegations{access: access, agents: known, records: records, rules: rules, telling: telling}
}

// Delegation returns a delegation to a person who may see it, or to a component on its own account when there
// is nobody.
func (d *Delegations) Delegation(ctx context.Context, by *agents.Person, id wire.ID) (*Delegation, error) {
	if by != nil {
		return d.visible(ctx, *by, id, by.ID)
	}
	found, err := d.records.Delegation(ctx, id, "")
	if err == nil && found == nil {
		err = refusal.Unknown()
	}
	return found, err
}

// visible returns a delegation that somebody may see, with its words if the reader is the delegator. For
// everybody else it does not exist.
func (d *Delegations) visible(
	ctx context.Context, by agents.Person, id wire.ID, reader wire.Pseudonym,
) (*Delegation, error) {
	found, err := d.inArea(ctx, by, id, reader)
	if err != nil || by.ID == found.Delegator {
		return found, err
	}
	answers, err := d.answers(ctx, by, found.Agent)
	if err != nil {
		return nil, err
	}
	if !answers {
		err = d.access.Require(ctx, agents.Read, by.Area)
	}
	if refusal.IsDenial(err) {
		return nil, refusal.Unknown()
	}
	if err != nil {
		return nil, err
	}
	return found, nil
}

// inArea returns a delegation of the area for which a person has signed in, with its words if the reader is the
// delegator.
func (d *Delegations) inArea(
	ctx context.Context, by agents.Person, id wire.ID, reader wire.Pseudonym,
) (*Delegation, error) {
	found, err := d.records.Delegation(ctx, id, reader)
	if err != nil {
		return nil, err
	}
	if found == nil || found.Area != by.Area {
		return nil, refusal.Unknown()
	}
	return found, nil
}

// answers reports whether a person answers for an agent.
func (d *Delegations) answers(ctx context.Context, by agents.Person, id wire.Pseudonym) (bool, error) {
	agent, err := d.agents.Agent(ctx, id)
	return err == nil && agent != nil && agent.AnsweredBy(by.ID), err
}

// List returns the delegations of an area that a person may see. K03 is asked only when there is something
// that does not concern them.
func (d *Delegations) List(ctx context.Context, by agents.Person, filter Filter) ([]Delegation, error) {
	filter.Area, filter.Reader = by.Area, by.ID
	hidden, err := d.records.Hidden(ctx, filter)
	if err != nil {
		return nil, err
	}
	if hidden {
		err := d.access.Require(ctx, agents.Read, by.Area)
		filter.Concerned = refusal.IsDenial(err)
		if err != nil && !filter.Concerned {
			return nil, err
		}
	}
	return d.records.Delegations(ctx, filter)
}
