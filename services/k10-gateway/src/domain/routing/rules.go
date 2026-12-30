// What the rules of an area say about a call (K10 LLD 3.1).

package routing

import (
	"cmp"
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
	// mode is that of the most specific rule that has one; floor is the highest of all.
	mode  string
	floor float64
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

// unproven says why the quality of a model does not suffice for a task type, or nothing.
func (g guidance) unproven(model catalogue.Model, task string) string {
	score, measured := model.Quality[task]
	switch {
	case !measured:
		return byScore
	case score < g.floor:
		return byFloor
	}
	return ""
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
	var modes [levels]string
	for _, rule := range ofTask {
		level, applies := reach(rule, call.Person, groups)
		if !applies {
			continue
		}
		if rule.Allow != nil {
			guide.allow = append(guide.allow, rule.Allow)
		}
		guide.deny = append(guide.deny, rule.Deny...)
		if rule.QualityFloor != nil {
			guide.floor = max(guide.floor, *rule.QualityFloor)
		}
		modes[level] = cmp.Or(modes[level], rule.Mode)
	}
	guide.mode = cmp.Or(modes[:]...)
	return guide, nil
}

// levels is how specific a rule can be: for a person (0), for a group (1), or for an area (2).
const levels = 3

// reach returns how specific a rule is, and whether it applies to a person.
func reach(rule catalogue.Rule, person wire.Pseudonym, groups []string) (level int, applies bool) {
	switch {
	case rule.User != "":
		return 0, rule.User == person
	case rule.Group != "":
		return 1, slices.Contains(groups, rule.Group)
	}
	return 2, true
}
