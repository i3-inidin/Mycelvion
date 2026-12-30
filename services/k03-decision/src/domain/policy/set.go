// Policy sets: what the rules of each tier may do, and reading a set (K03 LLD 5.1).

package policy

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/x/exp/ast"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Tier says whose rules a set holds and what they may do.
type Tier string

const (
	// Baseline is shipped with the product. Its rules only forbid, so nothing can weaken them.
	Baseline Tier = "baseline"
	// Default is shipped with the product. Its rules only permit, and an area can leave out single ones.
	Default Tier = "default"
	// Area holds the rules a customer has made for one area.
	Area Tier = "area"
)

// The annotations a rule can carry. Any other is refused: a misspelt feature would otherwise be a
// rule that applies although its feature is off.
const (
	annotationID      = "id"
	annotationReason  = "reason"
	annotationFeature = "feature"
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,127}$`)
	featurePattern = regexp.MustCompile(`^[a-z]+(\.[a-z0-9-]+)+$`)
)

// Rule is one policy of a set.
type Rule struct {
	// ID is what appears in decisions and in the evidence.
	ID string
	// Feature is the operator feature the rule belongs to, or empty (ADR-0028).
	Feature string

	policy *cedar.Policy
}

// Set is one version of a policy set, read and checked.
type Set struct {
	Name    string
	Tier    Tier
	Version int
	// Hash names the content of the set.
	Hash wire.Hash
	// Text has the rules as they were written; only the shipped sets keep it.
	Text string
	// Disabled are the rules of the default tier that do not apply in the area of this set.
	Disabled []string
	Rules    []Rule
}

// Fault says what is wrong with a rule.
type Fault struct {
	// Rule is the ID, or the line of a rule that has none.
	Rule   string
	Reason string
}

// Error implements error.
func (f *Fault) Error() string {
	return f.Rule + " " + f.Reason
}

// ReadRules reads the text of a set and checks every rule against the entity model and against what
// its tier allows. The error joins one Fault per finding.
func (s *Schema) ReadRules(set string, tier Tier, text []byte) ([]Rule, error) {
	policies, err := cedar.NewPolicyListFromBytes(set, text)
	if err != nil {
		return nil, err
	}
	rules := make([]Rule, 0, len(policies))
	var faults []error
	for _, policy := range policies {
		rule, found := s.readRule(set, tier, policy)
		if slices.ContainsFunc(rules, func(other Rule) bool { return other.ID == rule.ID }) {
			found = append(found, "has the ID of another rule")
		}
		for _, reason := range found {
			faults = append(faults, &Fault{rule.name(), reason})
		}
		rules = append(rules, rule)
	}
	return rules, errors.Join(faults...)
}

// readRule reads one rule and returns what is wrong with it.
func (s *Schema) readRule(set string, tier Tier, policy *cedar.Policy) (Rule, []string) {
	annotations := policy.Annotations()
	rule := Rule{
		ID: string(annotations[annotationID]), Feature: string(annotations[annotationFeature]), policy: policy,
	}
	var faults []string
	if !idPattern.MatchString(rule.ID) || !strings.HasPrefix(rule.ID, set+".") {
		faults = append(faults, fmt.Sprintf("needs an @id of small letters that begins with %q", set+"."))
	}
	if annotations[annotationReason] == "" {
		faults = append(faults, "needs a @reason")
	}
	for key := range annotations {
		if key != annotationID && key != annotationReason && key != annotationFeature {
			faults = append(faults, fmt.Sprintf("has the unknown annotation @%s", key))
		}
	}
	faults = append(faults, rule.breaches(tier, annotations)...)
	if err := s.validator.Policy(rule.name(), (*ast.Policy)(policy.AST())); err != nil {
		faults = append(faults, "does not fit the entity model: "+err.Error())
	}
	return rule, faults
}

// breaches returns what a rule of the tier may not do.
func (r Rule) breaches(tier Tier, annotations cedar.Annotations) []string {
	var faults []string
	permits := r.policy.Effect() == cedar.Permit
	if tier == Baseline && permits {
		faults = append(faults, "permits, but the baseline only forbids")
	}
	if tier == Default && !permits {
		faults = append(faults, "forbids, but an area could leave it out")
	}
	// Switching a feature off must only narrow, so a rule that forbids never depends on one.
	if _, bound := annotations[annotationFeature]; bound && (!permits || !featurePattern.MatchString(r.Feature)) {
		faults = append(faults, "names a feature in a rule that forbids, or not by its ID")
	}
	return faults
}

// name returns the ID of a rule, or its place in the text.
func (r Rule) name() string {
	if r.ID != "" {
		return r.ID
	}
	return fmt.Sprintf("rule in line %d", r.policy.Position().Line)
}
