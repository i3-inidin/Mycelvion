// Reading and proposing rules (K21 LLD 2.1).

package desk

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// Rules returns the rules in force to a person who may read them.
func (d *Desk) Rules(ctx context.Context) ([]rules.InForce, error) {
	if err := d.access.RequireRules(ctx, Read); err != nil {
		return nil, err
	}
	return d.records.RulesInForce(ctx)
}

// Propose lets a rule of a person watch. It takes the place of an earlier proposal with its ID, never
// that of a rule from the product or the configuration.
func (d *Desk) Propose(ctx context.Context, book Book, wanted rules.Rule) (rules.InForce, error) {
	if err := d.access.RequireRules(ctx, Manage); err != nil {
		return rules.InForce{}, err
	}
	complete, err := wanted.Complete()
	var fault *rules.Fault
	if errors.As(err, &fault) {
		return rules.InForce{}, &Refusal{Reason: InvalidRule, Detail: fault.Detail}
	}
	if err != nil {
		return rules.InForce{}, err
	}
	begins := rules.InForce{
		Setting: rules.Setting{Rule: complete, State: rules.Shadow, Origin: rules.Proposal},
		Version: 1, Since: wire.At(time.Now()),
	}
	latest, err := book.LatestRule(ctx, complete.ID)
	if err != nil {
		return rules.InForce{}, err
	}
	if latest != nil {
		if latest.State != rules.Retired && latest.Origin != rules.Proposal {
			return rules.InForce{}, &Refusal{Reason: RuleExists, Detail: "id: a rule in force has it already"}
		}
		begins.Version = latest.Version + 1
	}
	return begins, book.BeginRule(ctx, begins)
}
