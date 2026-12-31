// The actions about which only the shipped rules decide, in every area (K03 LLD 5.1): who administers policy sets,
// and who stops and releases. So no set locks out the people who would have to correct it, and K03 can also
// answer while it does not know the rules of an area.

package policy

import (
	"slices"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/x/exp/ast"
)

// fixed are these actions. None of the rules about them belongs to an operator feature.
var fixed = []string{"policy.read", "policy.manage", "policy.approve", "halt.order", "halt.release"}

// IsFixed reports whether only the shipped rules decide about an action.
func IsFixed(action string) bool {
	return slices.Contains(fixed, action)
}

// Fixed returns the actions in the scope of a rule about which only the shipped rules decide, and whether it names
// no others. What the conditions of a rule mean nobody can say in general, so they do not count.
func (r Rule) Fixed() (actions []string, isAll bool) {
	named := r.names()
	for _, action := range named {
		if IsFixed(action) {
			actions = append(actions, action)
		}
	}
	return actions, len(named) > 0 && len(actions) == len(named)
}

// names returns the actions in the scope of a rule, or nothing when it is about all of them.
func (r Rule) names() []string {
	var named []cedar.EntityUID
	switch scope := (*ast.Policy)(r.policy.AST()).Action.(type) {
	case ast.ScopeTypeEq:
		named = append(named, scope.Entity)
	case ast.ScopeTypeIn:
		named = append(named, scope.Entity)
	case ast.ScopeTypeInSet:
		named = scope.Entities
	}
	actions := make([]string, len(named))
	for index, action := range named {
		actions[index] = string(action.ID)
	}
	return actions
}

// plain returns the shipped rules that belong to no feature.
func (s *Shipped) plain() cedar.PolicyMap {
	rules := cedar.PolicyMap{}
	for _, rule := range slices.Concat(s.Baseline.Rules, s.Default.Rules) {
		if rule.Feature == "" {
			rules[cedar.PolicyID(rule.ID)] = rule.policy
		}
	}
	return rules
}
