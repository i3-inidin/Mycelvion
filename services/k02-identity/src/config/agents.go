// What the organisation decides about its agents (K02 LLD part 5, 4).

package config

import (
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

// AgentRules are what an area demands of its agents; what is missing keeps its default.
type AgentRules struct {
	// Area is empty for the rules of all areas that have none of their own.
	Area    wire.Area       `json:"area"`
	Ceiling agents.Autonomy `json:"autonomy_ceiling"`
	// GraceDays can be zero, which is not the default.
	GraceDays  *int `json:"grace_days"`
	ReviewDays int  `json:"review_days"`
}

// rules returns them for the domain.
func (r AgentRules) rules() agents.Rules {
	const day = 24 * time.Hour
	rules := agents.Standard()
	if r.Ceiling != "" {
		rules.Ceiling = r.Ceiling
	}
	if r.GraceDays != nil {
		rules.Grace = time.Duration(*r.GraceDays) * day
	}
	if r.ReviewDays != 0 {
		rules.Review = time.Duration(r.ReviewDays) * day
	}
	return rules
}

// RulesForAgents returns what each area demands of its agents.
func (c Configuration) RulesForAgents() (agents.AreaRules, error) {
	rules := agents.AreaRules{}
	for _, each := range c.AgentRules {
		if each.Area != "" && !slices.Contains(c.Areas, each.Area) {
			return nil, fmt.Errorf("agent_rules are for the area %q, which does not exist", each.Area)
		}
		if _, twice := rules[each.Area]; twice {
			return nil, fmt.Errorf("agent_rules has two entries for the area %q", each.Area)
		}
		rules[each.Area] = each.rules()
	}
	return rules, nil
}
