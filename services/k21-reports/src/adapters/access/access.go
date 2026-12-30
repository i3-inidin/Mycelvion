// Package access asks K03 what people may do with incidents and rules (K21 LLD 2.4; contract
// k03.decision.v1).
package access

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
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
