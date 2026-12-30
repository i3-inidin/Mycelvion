// Package access asks K03 who may manage an agent (K08 LLD 2; contract k03.decision.v1).
package access

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

// manage is the action of K04 that also covers the drafts and tests of an entry (contract
// k03.policy-schema.v1).
const manage = "registry.manage"

// K03 implements entries.Access.
type K03 struct {
	decisions *decision.Client
}

// New returns the access that K03 decides about.
func New(decisions *decision.Client) *K03 {
	return &K03{decisions: decisions}
}

// Manage implements entries.Access.
func (k *K03) Manage(ctx context.Context, entry entries.Entry) error {
	decided, err := k.decisions.Decide(ctx, decision.Question{Action: manage, Resource: decision.Resource{
		Type: "RegistryEntry", ID: string(entry.ID), Attributes: map[string]any{
			"area": entry.Area, "kind": entry.Kind, "risk_class": entry.Risk,
			"owner": entry.Owner, "responsible": entry.Responsible,
		},
	}})
	if err != nil {
		return err
	}
	if !decided.Allowed() {
		return &refusal.Denial{Evidence: decided.Evidence}
	}
	return nil
}
