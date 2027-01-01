// What the unit that answers k02.identity.v1 needs for the agents: K03, which decides about administrators,
// and K04, which admits agents (K02 LLD part 5).

package main

import (
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// openAgents connects the rules for agents with K03 and K04. Both need the tokens of K02 before they are
// ready, so K02 is ready without them (I-23); only the changes that need their answer halt.
func openAgents(
	base *unit.Base, made *parts, issuer *tokens.Issuer,
) (*agents.Agents, *delegations.Delegations, error) {
	// With fewer connections, K03 could wait for an answer of K02 while K02 waits for K03.
	base.Settings.Number("DATABASE_CONNECTIONS", postgres.LeastConnections, postgres.LeastConnections, 200)
	k03 := decision.Provider(base.Settings.Address("K03_ADDRESS"))
	k04 := registry.Provider(base.Settings.Address("K04_ADDRESS"))
	own, err := access.NewTokens(issuer, base.Catalogue)
	if err != nil {
		return nil, nil, err
	}
	catalogues := catalogue.NewFollower(calls(base, k03, nil), base.Catalogue, base.Log)
	base.Go("catalogues", catalogues.Run)
	base.Health.AddNotice("catalogues", catalogues.Current)
	rights := access.New(decision.NewClient(calls(base, k03, own), base.Catalogue), catalogues)
	known := agents.New(rights, registry.New(calls(base, k04, nil), base.Catalogue), made.agents, made.rules)
	return known, delegations.New(rights, made.agents, made.delegations, made.rules, made.telling), nil
}

// calls returns a client for another component. Only calls for a person need a source of tokens.
func calls(base *unit.Base, provider client.Provider, source client.Tokens) *client.Client {
	return client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, source)
}
