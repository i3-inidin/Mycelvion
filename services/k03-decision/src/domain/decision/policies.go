// Step 6: the rules of the area decide (K03 LLD 3.1 and 5).

package decision

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// askPolicies is step 6. A rule that cannot be evaluated denies, so somebody has to hear of it.
func (e *Engine) askPolicies(ctx context.Context, t *trial) error {
	faults, err := t.ask(ctx, e.Facts)
	if err != nil {
		return err
	}
	for _, fault := range faults {
		e.Alarm(ctx, fault, t.rules.Version)
	}
	return nil
}

// ask asks the rules about every resource without a finding, and returns the rules that could not be
// evaluated. When a rule looks for people K03 knows nothing about yet, K02 is asked first and the
// rules once more. That ends: every round is about new people, and a rule only looks as far as it is
// written.
func (t *trial) ask(ctx context.Context, source Facts) (map[string]policy.Fault, error) {
	faults := map[string]policy.Fault{}
	for open := t.open(); len(open) > 0; {
		var again []int
		var unknown []wire.Pseudonym
		for _, index := range open {
			result := t.evaluate(index)
			if news := t.news(result.Missing); len(news) > 0 {
				again, unknown = append(again, index), append(unknown, news...)
				continue
			}
			t.findings[index] = judge(result)
			for _, fault := range result.Faults {
				faults[fault.Rule] = fault
			}
		}
		if len(unknown) > 0 {
			if err := t.learn(ctx, source, unknown...); err != nil {
				return nil, err
			}
		}
		open = again
	}
	return faults, nil
}

// judge turns the answer of the rules into a finding.
func judge(result policy.Result) Finding {
	switch {
	case result.Allowed:
		return Finding{Allowed: true, Rules: result.Rules}
	case len(result.Rules) > 0:
		return Finding{Step: StepPolicies, Reason: RuleForbids, Rules: result.Rules}
	case len(result.Faults) > 0:
		broken := make([]string, len(result.Faults))
		for index, fault := range result.Faults {
			broken[index] = fault.Rule
		}
		slices.Sort(broken)
		return Finding{Step: StepPolicies, Reason: RuleError, Rules: broken}
	}
	return Finding{Step: StepPolicies, Reason: NoPermit}
}
