// Tests of what an organisation decides about its agents (contract k02.configuration.v1, agent_rules).

package config_test

import (
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

// withRules returns a configuration with rules for agents.
func withRules(rules string) []byte {
	return []byte(`{"areas": ["labs", "trade", "works"], "connections": [],
		"audiences": [{"name": "k01", "for": ["k05"]}], "agent_rules": [` + rules + `]}`)
}

func TestTheConfigurationSaysWhatAnAreaDemandsOfItsAgents(t *testing.T) {
	const day = 24 * time.Hour
	read, err := config.Parse(withRules(`{"autonomy_ceiling": "supervised", "review_days": 90},
    {"area": "works", "autonomy_ceiling": "assist", "grace_days": 0, "delegation_days": 20, "confirmation_days": 5},
    {"area": "labs"}`))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := read.RulesForAgents()
	if err != nil {
		t.Fatal(err)
	}
	if expected := (agents.AreaRules{
		"": {
			Ceiling: agents.Supervised, Grace: 7 * day, Review: 90 * day, Delegation: 90 * day, Confirmation: 30 * day,
		},
		"works": {Ceiling: agents.Assist, Review: 180 * day, Delegation: 20 * day, Confirmation: 5 * day},
		"labs":  agents.Standard(),
	}); !maps.Equal(rules, expected) {
		t.Errorf("rules %+v", rules)
	}
}

func TestFaultyRulesForAgentsAreRefused(t *testing.T) {
	for name, rules := range map[string]string{
		"an unknown area":        `{"area": "nowhere"}`,
		"an area twice":          `{"area": "works"}, {"area": "works", "review_days": 90}`,
		"two for all others":     `{"review_days": 30}, {"review_days": 90}`,
		"an unknown autonomy":    `{"autonomy_ceiling": "free"}`,
		"reviews once a year":    `{"review_days": 365}`,
		"no reviews":             `{"review_days": 0}`,
		"more than a month":      `{"grace_days": 31}`,
		"a member that is wrong": `{"colour": "blue"}`,
	} {
		if _, err := config.Parse(withRules(rules)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
