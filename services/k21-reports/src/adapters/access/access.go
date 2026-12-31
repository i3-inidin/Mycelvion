// Package access asks K03 what people may do with incidents and rules (K21 LLD 2.4; contract
// k03.decision.v1).
package access

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// installation is the ID of the rules: every installation has one set of them.
const installation = "installation"

// K03 implements desk.Access.
type K03 struct {
	decisions *decision.Client
}

// New returns the access that K03 decides about.
func New(decisions *decision.Client) *K03 {
	return &K03{decisions: decisions}
}

// RequireRules implements desk.Access.
func (k *K03) RequireRules(ctx context.Context, action desk.Action) error {
	return k.require(ctx, action, decision.Resource{Type: "IncidentRules", ID: installation})
}

// Require implements desk.Access.
func (k *K03) Require(ctx context.Context, action desk.Action, about desk.Matter) error {
	return k.require(ctx, action, resource(about))
}

// Readable implements desk.Access.
func (k *K03) Readable(ctx context.Context, all []desk.Matter) ([]bool, error) {
	resources := make([]decision.Resource, len(all))
	for index, each := range all {
		resources[index] = resource(each)
	}
	decided, err := k.decisions.DecideAll(ctx, string(desk.Read), resources)
	return decided.Results, err
}

// resource describes an incident as Incident of the policy schema. An empty list of owners says that
// nobody but operations answers for it.
func resource(about desk.Matter) decision.Resource {
	return decision.Resource{Type: "Incident", ID: string(about.ID), Attributes: map[string]any{
		"area": about.Area, "owners": append([]wire.Pseudonym{}, about.Owners...),
	}}
}

// require returns nil when the person behind the call may do something, otherwise a denial.
func (k *K03) require(ctx context.Context, action desk.Action, resource decision.Resource) error {
	decided, err := k.decisions.Decide(ctx, decision.Question{Action: string(action), Resource: resource})
	if err != nil {
		return err
	}
	if !decided.Allowed() {
		return &desk.Denial{Evidence: decided.Evidence}
	}
	return nil
}
