// Step 4: an agent acts for the principal (K03 LLD 3.1 to 3.3).

package decision

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	// planner is the component that asks about the steps of a plan before it signs the plan. No step
	// exists then.
	planner = "k02"
	// byPerson is the autonomy when no agent acts.
	byPerson = "person"
)

// autonomies are the degrees of freedom an agent can have, the lowest first.
var autonomies = []string{"assist", "supervised", "unattended"}

// checkDelegation is step 4: the agent may act in this area, for this principal and under this
// delegation. The delegation, the token and the step of the signed plan cover what it asks for.
func (e *Engine) checkDelegation(ctx context.Context, t *trial) error {
	token := t.call.Token
	named := instanceOf(token)
	if named.Agent == "" {
		// A service account acts through its agent only.
		t.deny(StepDelegation, AgentUnknown)
		return nil
	}
	found, err := e.Agents.Acting(ctx, named, t.claims())
	if err != nil {
		return err
	}
	t.askedAt(found.Asked)
	t.acting = found
	if reason := refuse(token, found); reason != "" {
		t.deny(StepDelegation, reason)
		return nil
	}
	if err := e.checkScopes(ctx, t); err != nil {
		return err
	}
	if t.call.Caller != planner {
		t.checkStep()
	}
	t.showDelegation()
	return nil
}

// instanceOf returns the agent in the actor chain of a token and the instance of it that acts.
func instanceOf(token *callctx.Token) facts.Instance {
	for actor := token.Actor; actor != nil; actor = actor.Actor {
		if actor.Subject.IsAgent() {
			return facts.Instance{Agent: actor.Subject, Runtime: actor.Runtime}
		}
	}
	return facts.Instance{}
}

// claims returns what the token says the agent does for the principal.
func (t *trial) claims() facts.Claims {
	token := t.call.Token
	claimed := facts.Claims{Principal: token.Subject, Delegation: token.Delegation, Requester: token.Requester}
	if token.Step != nil && t.call.Caller != planner {
		claimed.Step = fmt.Sprintf("%s/%d", token.Step.Plan, token.Step.Number)
	}
	return claimed
}

// refuse returns why nothing of this can happen, whatever it is about; an empty reason if it can.
func refuse(token *callctx.Token, found facts.Acting) Reason {
	if reason := refuseAgent(token, found.Agent); reason != "" {
		return reason
	}
	delegation := found.Delegation
	switch {
	case delegation == nil:
		return DelegationUnknown
	case delegation.State == string(ReviewOverdue):
		return ReviewOverdue
	case delegation.State != active:
		return DelegationInactive
	case delegation.Agent != found.Agent.ID, delegation.Area != token.Area:
		return DelegationMismatch
	case token.Requester != "" && found.Requester == nil:
		return RequesterUnknown
	}
	return ""
}

// refuseAgent returns why an agent must not act for the principal of a token in its area.
func refuseAgent(token *callctx.Token, agent *facts.Agent) Reason {
	switch {
	case agent == nil:
		return AgentUnknown
	case agent.State != active, agent.Runtime == nil, time.Unix(token.IssuedAt, 0).Before(agent.RevokedBefore):
		return AgentInactive
	case !slices.Contains(agent.Areas, string(token.Area)):
		return AgentOtherArea
	case len(agent.Blocked) > 0:
		return Reason(agent.Blocked[0])
	case agent.Runtime.Person != "" && agent.Runtime.Person != token.Subject:
		// The personal instance of somebody else.
		return DelegationMismatch
	case accountOf(token.Subject) != agent.Account:
		// An organisational agent acts for its account only, and an account through its own agent only.
		return DelegationMismatch
	}
	return ""
}

// accountOf returns a principal that is a service account, or nothing.
func accountOf(principal wire.Pseudonym) wire.Pseudonym {
	if principal.IsServiceAccount() {
		return principal
	}
	return ""
}

// showDelegation tells the rules who acts for the principal, how freely, and who talks to the agent.
func (t *trial) showDelegation() {
	token, agent, delegation := t.call.Token, t.acting.Agent, t.acting.Delegation
	t.circumstances.Agent = string(agent.ID)
	t.circumstances.Autonomy = lowest(delegation.Autonomy, agent.Ceiling, token.Autonomy)
	t.circumstances.Delegation = &policy.Delegation{
		ID: string(delegation.ID), Mode: delegation.Mode, Autonomy: delegation.Autonomy,
	}
	t.circumstances.InstructedBy = string(token.Instructor)
	if party := t.acting.Requester; party != nil {
		t.circumstances.Requester = party.ID
		t.show(policy.ExternalParty{
			ID: party.ID, Level: party.Level, Channel: party.Channel, Reference: party.Reference, Domain: party.Domain,
		}.Entity())
	}
}

// lowest returns the lowest of several autonomies. A word K03 does not know counts as the lowest there is.
func lowest(given ...string) string {
	place := len(autonomies) - 1
	for _, each := range given {
		place = min(place, max(slices.Index(autonomies, each), 0))
	}
	return autonomies[place]
}
