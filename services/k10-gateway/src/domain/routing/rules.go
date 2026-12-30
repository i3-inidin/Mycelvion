// What the rules of an area say about a call (K10 LLD 3.1).

package routing

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// guidance is what all rules that apply to a call say together.
type guidance struct {
	// allow has one list per rule that has one, and a model must be in each of them.
	allow [][]string
	deny  []string
}

// allows reports whether the rules let a model take the call.
func (g guidance) allows(model catalogue.Model) bool {
	for _, list := range g.allow {
		if !slices.ContainsFunc(list, model.Named) {
			return false
		}
	}
	return !slices.ContainsFunc(g.deny, model.Named)
}

// guide returns what the rules say about a call. K02 is asked for the groups of the person only if
// one of the rules is for a group.
func (r *Router) guide(ctx context.Context, rules catalogue.Rules, call Call) (guidance, error) {
	ofTask := slices.DeleteFunc(slices.Clone(rules.List), func(rule catalogue.Rule) bool {
		return rule.Task != call.Task
	})
	var groups []string
	if slices.ContainsFunc(ofTask, func(rule catalogue.Rule) bool { return rule.Group != "" }) {
		var err error
		if groups, err = r.People.Groups(ctx, call.Person); err != nil {
			return guidance{}, err
		}
	}
	var guide guidance
	for _, rule := range ofTask {
		if !applies(rule, call.Person, groups) {
			continue
		}
		if rule.Allow != nil {
			guide.allow = append(guide.allow, rule.Allow)
		}
		guide.deny = append(guide.deny, rule.Deny...)
	}
	return guide, nil
}

// applies reports whether a rule is for everybody, for a group of the person or for the person.
func applies(rule catalogue.Rule, person wire.Pseudonym, groups []string) bool {
	switch {
	case rule.User != "":
		return rule.User == person
	case rule.Group != "":
		return slices.Contains(groups, rule.Group)
	}
	return true
}
