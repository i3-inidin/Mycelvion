// Who may change an agent (K02 LLD part 5, 4).

package agents

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// open returns an agent for a change. An agent of another area does not exist for the caller.
func (a *Agents) open(ctx context.Context, book Book, by Person, id wire.Pseudonym) (Definition, error) {
	found, err := book.Agent(ctx, id)
	if err != nil {
		return Definition{}, err
	}
	if found == nil || found.Area != by.Area {
		return Definition{}, refusal.Unknown()
	}
	return *found, nil
}

// mayChange makes sure that somebody may make a change.
func (a *Agents) mayChange(ctx context.Context, by Person, agent Definition, wanted Change) error {
	if by.ID == agent.Owner || by.ID == agent.Responsible && wanted.switches() {
		return nil
	}
	if err := a.manages(ctx, by, agent); err != nil {
		return err
	}
	if wanted.people() {
		return refusal.New(refusal.Denied, "only the owner hands an agent over, administrators propose a reassignment")
	}
	return nil
}

// manages makes sure that somebody may manage the agents of an area. Who may not even see the agent does
// not learn from the refusal that it exists.
func (a *Agents) manages(ctx context.Context, by Person, agent Definition) error {
	denied := a.access.Require(ctx, Manage, agent.Area)
	if !refusal.IsDenial(denied) {
		return denied
	}
	if err := a.visible(ctx, by, agent); err != nil {
		return err
	}
	return denied
}

// withoutAccounts is the answer to whoever wants an agent that acts under a service account.
func withoutAccounts() error {
	return refusal.New(refusal.NotBuilt, "service accounts do not exist yet")
}
