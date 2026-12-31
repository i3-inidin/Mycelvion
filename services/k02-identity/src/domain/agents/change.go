// How agents come into being and change (K02 LLD part 5, 4).

package agents

import (
	"context"
	"reflect"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// Basis says which agent a change is for, and which of its revisions the person has seen.
type Basis struct {
	Agent    wire.Pseudonym
	Revision int64
}

// Change is what somebody wants to change; what is missing stays as it is (AgentDefinitionChange in the
// contract).
type Change struct {
	Name        string         `json:"name"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Account     wire.Pseudonym `json:"service_account"`
	Ceiling     Autonomy       `json:"autonomy_ceiling"`
	MaxRuntime  *wire.Duration `json:"max_runtime"`
	Scopes      []string       `json:"allowed_scopes"`
	Entry       wire.ID        `json:"admission_ref"`
	State       State          `json:"state"`
}

// people reports whether somebody else is to answer for the agent.
func (c Change) people() bool {
	return c.Owner != "" || c.Responsible != ""
}

// switches reports whether the agent is only switched on or off.
func (c Change) switches() bool {
	state := c.State
	c.State = ""
	return (state == Active || state == Suspended) && reflect.DeepEqual(c, Change{})
}

// applied returns the terms after the change.
func (c Change) applied(terms Terms) Terms {
	replace(&terms.Name, c.Name)
	replace(&terms.Owner, c.Owner)
	replace(&terms.Responsible, c.Responsible)
	replace(&terms.Ceiling, c.Ceiling)
	replace(&terms.Entry, c.Entry)
	if c.MaxRuntime != nil {
		terms.MaxRuntime = *c.MaxRuntime
	}
	if c.Scopes != nil {
		terms.Scopes = c.Scopes
	}
	return terms
}

// replace takes over a value that somebody has given.
func replace[T comparable](value *T, given T) {
	var nothing T
	if given != nothing {
		*value = given
	}
}

// Create adds a draft. Its owner does that, or somebody who may manage the agents of the area.
func (a *Agents) Create(ctx context.Context, book Book, by Person, wanted Terms) (Definition, error) {
	switch {
	case wanted.Area != by.Area:
		return Definition{}, refusal.New(refusal.InvalidAgent, "its area is the one for which the caller has signed in")
	case wanted.Account != "":
		return Definition{}, withoutAccounts()
	}
	if by.ID != wanted.Owner {
		if err := a.access.Require(ctx, Manage, wanted.Area); err != nil {
			return Definition{}, err
		}
	}
	limits := Change{Ceiling: wanted.Ceiling, MaxRuntime: &wanted.MaxRuntime, Scopes: wanted.Scopes}
	if err := a.within(wanted.Area, limits); err != nil {
		return Definition{}, err
	}
	if err := a.present(ctx, book, wanted); err != nil {
		return Definition{}, err
	}
	// Somebody confirms the qualification of the responsible person before the agent works at all.
	made, _, err := book.Save(ctx, Definition{
		ID: directory.NewPseudonym("a"), Terms: wanted, State: Draft, Qualification: wire.Now(),
	}, Event{Kind: WasCreated})
	return made, err
}

// Change changes an agent, or switches it on or off.
func (a *Agents) Change(
	ctx context.Context, book Book, by Person, basis Basis, wanted Change,
) (Definition, error) {
	agent, err := a.open(ctx, book, by, basis.Agent)
	if err != nil {
		return Definition{}, err
	}
	if err := a.mayChange(ctx, by, agent, wanted); err != nil {
		return Definition{}, err
	}
	kind, err := next(agent, basis, wanted)
	if err != nil {
		return Definition{}, err
	}
	now, changed := time.Now(), agent
	changed.Terms = wanted.applied(agent.Terms)
	if kind != WasChanged {
		changed.State = wanted.State
	} else if reflect.DeepEqual(changed.Terms, agent.Terms) {
		return agent, nil // there is nothing to keep, and nothing to prove
	}
	if err := a.checked(ctx, book, changed, wanted, now); err != nil {
		return Definition{}, err
	}
	a.schedule(agent, &changed, now)
	kept, _, err := book.Save(ctx, changed, Event{Kind: kind})
	return kept, err
}

// next returns what a change makes of an agent, if its state lets anybody change it like that.
func next(agent Definition, basis Basis, wanted Change) (EventKind, error) {
	switch {
	case agent.Revision != basis.Revision:
		return "", refusal.New(refusal.Changed, "somebody has changed the agent since the caller has read it")
	case agent.State == Retired:
		return "", refusal.New(refusal.WrongState, "the agent is retired, which is the end")
	case wanted.Account != "":
		return "", withoutAccounts()
	case wanted.State == "" || wanted.State == agent.State:
		return WasChanged, nil
	case wanted.State == Suspended && agent.State == Draft:
		return "", refusal.New(refusal.WrongState, "the agent is a draft and does nothing that could be stopped")
	case wanted.State == Suspended:
		return WasSuspended, nil
	case wanted.State == Retired:
		return WasRetired, nil
	}
	return WasActivated, nil
}

// checked makes sure that an agent can be as somebody wants it now.
func (a *Agents) checked(
	ctx context.Context, book Book, changed Definition, wanted Change, now time.Time,
) error {
	if err := a.within(changed.Area, wanted); err != nil {
		return err
	}
	if changed.State == Active {
		return a.ready(ctx, book, changed, now)
	}
	if wanted.people() {
		return a.present(ctx, book, changed.Terms)
	}
	return nil
}

// schedule sets when somebody has to review a changed agent.
func (a *Agents) schedule(before Definition, changed *Definition, now time.Time) {
	rules := a.rules.Of(changed.Area)
	// Whoever oversees the agent from now on has shown nobody yet that they can.
	soon := wire.At(now.Add(rules.Grace))
	if changed.Responsible != before.Responsible && soon.Before(changed.Qualification.Time) {
		changed.Qualification = soon
	}
	if changed.State == Active && changed.Oversight.IsZero() {
		changed.Oversight = wire.At(now.Add(rules.Review))
	}
}
