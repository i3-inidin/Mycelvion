// The rules in force in one area and their answer to a question (K03 LLD 5.1 and 5.2).

package policy

import (
	"fmt"
	"slices"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxRules is how many rules can permit, and how many can forbid: an entry in the evidence names every
// rule that determined the result, and it has room for so many (K13 LLD 2.2).
const maxRules = 200

// Combination holds the rules that apply in an area. It never changes, so any number of questions can
// use it at the same time.
type Combination struct {
	// Version names the rules, as <baseline>.<default>.<hash>. It changes only when they change.
	Version string

	schema *Schema
	rules  cedar.PolicyMap
	// shipped are those that alone decide about the fixed actions.
	shipped cedar.PolicyMap
}

// combine puts the rules of all sets together. A rule of the default tier that a set of the area disables
// is left out, and so is every rule whose feature is not on.
func (s *Sets) combine(on []string) (*Combination, error) {
	combined := &Combination{schema: s.shipped.Schema, rules: cedar.PolicyMap{}, shipped: s.shipped.plain()}
	var disabled []string
	for _, set := range s.own {
		disabled = append(disabled, set.Disabled...)
	}
	left, permits := []string{}, 0
	for _, set := range s.all() {
		for _, rule := range set.Rules {
			if _, taken := combined.rules[cedar.PolicyID(rule.ID)]; taken {
				return nil, fmt.Errorf("rule %s is in two sets", rule.ID)
			}
			off := rule.Feature != "" && !slices.Contains(on, rule.Feature)
			if off || set.Tier == Default && slices.Contains(disabled, rule.ID) {
				left = append(left, rule.ID)
				continue
			}
			combined.rules[cedar.PolicyID(rule.ID)] = rule.policy
			if rule.policy.Effect() == cedar.Permit {
				permits++
			}
		}
	}
	if forbids := len(combined.rules) - permits; max(permits, forbids) > maxRules {
		return nil, fmt.Errorf("%d rules permit and %d forbid; there can be %d of each", permits, forbids, maxRules)
	}
	var err error
	combined.Version, err = s.version(left)
	return combined, err
}

// version returns the name of a combination: the sets it was made from and what was left out.
func (s *Sets) version(left []string) (string, error) {
	sets := map[string]wire.Hash{}
	for _, set := range s.all() {
		sets[set.Name] = set.Hash
	}
	slices.Sort(left)
	text, err := wire.Canonical(map[string]any{"sets": sets, "left_out": left})
	if err != nil {
		return "", err
	}
	digest, err := wire.SHA256(text).Bytes()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d.%d.%x", s.shipped.Baseline.Version, s.shipped.Default.Version, digest[:8]), nil
}

// Result is the answer of the rules to one question.
type Result struct {
	Allowed bool
	// Rules are the IDs of the rules that determined the result, in alphabetical order: those that
	// forbid, or those that permit. Without any, nothing permits the question.
	Rules []string
	// Faults are the rules that could not be evaluated.
	Faults []Fault
	// Missing are the people whose facts a rule looked for and did not find. Once they are known, the
	// result can be another one: a rule may ask whether somebody has a manager at all.
	Missing []string
}

// Evaluate asks the rules, about a fixed action only the shipped ones. A rule that cannot be evaluated could
// be one that forbids, so the result is never an allow then; Cedar itself would skip the rule.
func (c *Combination) Evaluate(request cedar.Request, entities cedar.EntityGetter) Result {
	rules := c.rules
	if IsFixed(string(request.Action.ID)) {
		rules = c.shipped
	}
	seen := &view{schema: c.schema, entities: entities}
	decision, diagnostic := cedar.Authorize(rules, seen, request)
	result := Result{
		Allowed: decision == cedar.Allow && len(diagnostic.Errors) == 0, Rules: []string{}, Missing: seen.missing,
	}
	for _, each := range diagnostic.Errors {
		result.Faults = append(result.Faults, Fault{Rule: string(each.PolicyID), Reason: each.Message})
	}
	if decision == cedar.Allow && !result.Allowed {
		return result
	}
	for _, each := range diagnostic.Reasons {
		result.Rules = append(result.Rules, string(each.PolicyID))
	}
	slices.Sort(result.Rules)
	return result
}
