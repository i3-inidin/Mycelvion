// Package access asks K03 what people may do with the agents of an area (K02 LLD part 5, 4; contract
// k03.decision.v1). K03 asks K02 for the facts about the person before it answers.
package access

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// K03 implements agents.Access.
type K03 struct {
	decisions  *decision.Client
	catalogues *catalogue.Follower
}

// New returns the access that K03 decides about.
func New(decisions *decision.Client, catalogues *catalogue.Follower) *K03 {
	return &K03{decisions: decisions, catalogues: catalogues}
}

// Require implements agents.Access.
func (k *K03) Require(ctx context.Context, action agents.Action, area wire.Area) error {
	decided, err := k.decisions.Decide(ctx, decision.Question{
		Action: string(action),
		Resource: decision.Resource{
			Type: "IdentityScope", ID: string(area), Attributes: map[string]any{"area": area},
		},
	})
	if err != nil {
		return err
	}
	if !decided.Allowed() {
		return &refusal.Denial{Evidence: decided.Evidence}
	}
	return nil
}

// Scope implements agents.Access.
func (k *K03) Scope(resource string) (known bool, err error) {
	current, err := k.catalogues.Catalogue()
	if err != nil {
		return false, err
	}
	_, known = current.Covered(resource)
	return known, nil
}
