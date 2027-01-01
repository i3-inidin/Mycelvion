// Facts for decisions about people, services and agents (K02 LLD 3.5; operation getFacts).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// factsAge is how long K03 may use facts without asking again (K03 LLD 4).
const factsAge = "max-age=10"

// People finds people by their pseudonym.
type People interface {
	// Get returns nil when there is no such person.
	Get(ctx context.Context, pseudonym wire.Pseudonym) (*directory.Person, error)
}

// Facts is where the facts about a principal come from: people from the directory, their roles and the
// services from the configuration, agents from those who answer for them, and delegations from people.
type Facts struct {
	People      People
	Roles       directory.Roles
	Services    tokens.Services
	Agents      *agents.Agents
	Delegations delegations.Records
}

// principalFacts are the facts about a person, a service or an agent (Facts in the contract).
type principalFacts struct {
	Principal     wire.Pseudonym   `json:"principal"`
	Kind          string           `json:"kind"`
	State         string           `json:"state"`
	Areas         []wire.Area      `json:"areas"`
	Groups        []string         `json:"groups"`
	Roles         []roleInArea     `json:"roles,omitzero"`
	Manager       wire.Pseudonym   `json:"manager,omitzero"`
	RevokedBefore wire.Timestamp   `json:"revoked_before,omitzero"`
	Agent         *agentFacts      `json:"agent,omitzero"`
	Delegation    *delegationFacts `json:"delegation,omitzero"`
	AsOf          wire.Timestamp   `json:"as_of"`
}

// roleInArea is a role of a person and an area in which it holds.
type roleInArea struct {
	Role string    `json:"role"`
	Area wire.Area `json:"area"`
}

// agentFacts are what only an agent has (AgentFacts in the contract).
type agentFacts struct {
	Ceiling agents.Autonomy `json:"autonomy_ceiling"`
	Blocked []string        `json:"blocked"`
	Entry   wire.ID         `json:"admission_ref,omitzero"`
	Account wire.Pseudonym  `json:"service_account,omitzero"`
}

// delegationFacts are those of a delegation by which an agent acts for the principal (DelegationFacts in the
// contract).
type delegationFacts struct {
	ID       wire.ID           `json:"id"`
	Agent    wire.Pseudonym    `json:"agent"`
	Area     wire.Area         `json:"area"`
	Scopes   []string          `json:"scopes"`
	Mode     delegations.Mode  `json:"mode"`
	Autonomy agents.Autonomy   `json:"autonomy"`
	State    delegations.State `json:"state"`
}

// notBuilt are the parts of the facts that come with agents at work. Leaving one out would say that it does
// not belong to the principal.
var notBuilt = []string{"step", "runtime", "requester"}

// answer answers getFacts.
func (f Facts) answer(ctx context.Context, request *server.Request) (*server.Answer, error) {
	for _, part := range notBuilt {
		if request.Query.Has(part) {
			return nil, Catalogue.New("unavailable.not_built", problem.WithDetail("facts about a "+part))
		}
	}
	found, err := f.about(ctx, wire.Pseudonym(request.Path["principal"]))
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, Catalogue.New("invalid.not_found")
	}
	if id := request.Query.Get("delegation"); id != "" {
		if found.Delegation, err = f.delegation(ctx, wire.ID(id), found); err != nil {
			return nil, err
		}
	}
	return server.JSON(http.StatusOK, found).WithHeader("Cache-Control", factsAge), nil
}

// about returns what is known about a principal, or nil when there is none.
func (f Facts) about(ctx context.Context, principal wire.Pseudonym) (*principalFacts, error) {
	if service, listed := f.Services[principal]; listed {
		return &principalFacts{
			Principal: principal, Kind: "service", State: string(directory.Active), Areas: service.Areas,
			AsOf: wire.Now(),
		}, nil
	}
	if principal.IsAgent() {
		return f.agent(ctx, principal)
	}
	return f.person(ctx, principal)
}

// delegation returns the facts about a delegation of a principal, or nil when this principal has given none
// like that. Then K03 finds nothing in the answer and permits nothing.
func (f Facts) delegation(ctx context.Context, id wire.ID, about *principalFacts) (*delegationFacts, error) {
	found, err := f.Delegations.Delegation(ctx, id, "")
	if err != nil || found == nil || found.Delegator != about.Principal {
		return nil, err
	}
	return &delegationFacts{
		ID: found.ID, Agent: found.Agent, Area: found.Area, Scopes: found.Scopes, Mode: found.Mode,
		Autonomy: found.Autonomy, State: found.State,
	}, nil
}

// person returns the facts about a person.
func (f Facts) person(ctx context.Context, pseudonym wire.Pseudonym) (*principalFacts, error) {
	person, err := f.People.Get(ctx, pseudonym)
	if err != nil || person == nil {
		return nil, err
	}
	roles, groups := f.Roles.Of(person)
	facts := &principalFacts{
		Principal: pseudonym, Kind: "person", State: string(person.State),
		Areas: person.Areas, Groups: groups, Manager: person.Manager, AsOf: wire.At(person.AsOf),
	}
	for _, role := range roles {
		facts.Roles = append(facts.Roles, roleInArea{Role: role.Name, Area: role.Area})
	}
	if !person.RevokedBefore.IsZero() {
		facts.RevokedBefore = wire.At(person.RevokedBefore)
	}
	return facts, nil
}

// agent returns the facts about an agent.
func (f Facts) agent(ctx context.Context, pseudonym wire.Pseudonym) (*principalFacts, error) {
	found, err := f.Agents.Standing(ctx, pseudonym)
	if err != nil || found == nil {
		return nil, err
	}
	return &principalFacts{
		Principal: pseudonym, Kind: "agent", State: string(found.State), Areas: []wire.Area{found.Area},
		RevokedBefore: found.RevokedBefore, AsOf: wire.At(found.AsOf),
		Agent: &agentFacts{
			Ceiling: found.Ceiling, Blocked: found.Blocked(), Entry: found.Entry, Account: found.Account,
		},
	}, nil
}
