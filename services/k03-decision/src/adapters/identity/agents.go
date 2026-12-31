// Questions to K02 about agents and about what their tokens claim (K02 LLD 3.5).

package identity

import (
	"context"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

// agent is the part of the answer about the definition of an agent.
type agent struct {
	Ceiling string         `json:"autonomy_ceiling"`
	Blocked []string       `json:"blocked"`
	Entry   string         `json:"admission_ref"`
	Account wire.Pseudonym `json:"service_account"`
}

// step is the part about a step of a task plan.
type step struct {
	Open    bool       `json:"open"`
	Planned facts.Step `json:"planned"`
}

// Agent is part of facts.AgentSource.
func (f *Facts) Agent(ctx context.Context, named facts.Instance) (*facts.Agent, error) {
	found, err := f.ask(ctx, named.Agent, parameters(map[string]string{"runtime": string(named.Runtime)}))
	if found == nil || err != nil {
		return nil, err
	}
	return &facts.Agent{
		ID: named.Agent, State: found.State, Areas: found.Areas, Ceiling: found.Agent.Ceiling,
		Blocked: found.Agent.Blocked, Entry: found.Agent.Entry, Account: found.Agent.Account,
		RevokedBefore: found.RevokedBefore.Time, Runtime: found.Runtime,
	}, nil
}

// Delegated is part of facts.AgentSource.
func (f *Facts) Delegated(ctx context.Context, claims facts.Claims) (facts.Delegated, error) {
	found, err := f.ask(ctx, claims.Principal, parameters(map[string]string{
		"delegation": string(claims.Delegation), "step": claims.Step, "requester": claims.Requester,
	}))
	if found == nil || err != nil {
		return facts.Delegated{}, err
	}
	held := facts.Delegated{Delegation: found.Delegation, Requester: found.Requester}
	if found.Step != nil {
		held.Step = &found.Step.Planned
		held.Step.Open = found.Step.Open
	}
	return held, nil
}

// parameters returns what a token names as a query, without what it does not name.
func parameters(named map[string]string) url.Values {
	query := url.Values{}
	for name, value := range named {
		if value != "" {
			query.Set(name, value)
		}
	}
	return query
}
