// Package access asks K03 what people may do with the entries of the registry (K04 LLD 3; contract
// k03.decision.v1).
package access

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// K03 implements registry.Access.
type K03 struct {
	decisions *decision.Client
}

// New returns the access that K03 decides about.
func New(decisions *decision.Client) *K03 {
	return &K03{decisions: decisions}
}

// Require implements registry.Access.
func (k *K03) Require(
	ctx context.Context, action registry.Action, entry registry.Entry, area wire.Area,
) error {
	decided, err := k.decisions.Decide(ctx, decision.Question{
		Action: string(action), Resource: resource(entry, area),
	})
	if err != nil {
		return err
	}
	if !decided.Allowed() {
		return &registry.Denial{Evidence: decided.Evidence}
	}
	return nil
}

// Readable implements registry.Access.
func (k *K03) Readable(ctx context.Context, entries []registry.Entry, area wire.Area) ([]bool, error) {
	resources := make([]decision.Resource, len(entries))
	for index, entry := range entries {
		resources[index] = resource(entry, area)
	}
	decided, err := k.decisions.DecideAll(ctx, string(registry.Read), resources)
	return decided.Results, err
}

// Purpose implements registry.Access.
func (k *K03) Purpose(ctx context.Context, id string) (known, agents bool, err error) {
	catalogues, err := k.decisions.Catalogues(ctx)
	if err != nil {
		return false, false, err
	}
	purpose, known := catalogues.Purpose(id)
	return known, purpose.AgentsAllowed, nil
}

// DataClasses implements registry.Access.
func (k *K03) DataClasses(ctx context.Context) ([]string, error) {
	catalogues, err := k.decisions.Catalogues(ctx)
	if err != nil {
		return nil, err
	}
	classes := make([]string, len(catalogues.DataClasses))
	for index, class := range catalogues.DataClasses {
		classes[index] = class.ID
	}
	return classes, nil
}

// resource describes an entry in one area as RegistryEntry of the policy schema.
func resource(entry registry.Entry, area wire.Area) decision.Resource {
	return decision.Resource{Type: "RegistryEntry", ID: string(entry.ID), Attributes: map[string]any{
		"area": area, "kind": entry.Kind, "risk_class": entry.Risk,
		"owner": entry.Owner, "responsible": entry.Responsible,
	}}
}
