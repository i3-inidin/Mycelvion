package agents_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

func TestWhoCreatesAnAgent(t *testing.T) {
	for name, test := range map[string]struct {
		by       wire.Pseudonym
		entitled agents.Action
		change   func(*agents.Terms)
		expected string
	}{
		"its owner":              {by: owner},
		"an administrator":       {by: other, entitled: agents.Manage},
		"somebody who reads":     {by: other, entitled: agents.Read, expected: "denied"},
		"the responsible person": {by: overseer, expected: "denied"},
		"an owner who is gone": {by: other, entitled: agents.Manage, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.Owner = gone }},
		"nobody oversees it": {by: owner, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.Responsible = gone }},
		"another area": {by: owner, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.Area = "trade" }},
		"no running time": {by: owner, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.MaxRuntime = 0 }},
		"more than a day": {by: owner, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.MaxRuntime = wire.Duration(day + time.Second) }},
		"more than the area allows": {by: owner, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.Ceiling = agents.Unattended }},
		"a scope without a pattern": {by: owner, expected: "invalid.agent",
			change: func(wanted *agents.Terms) { wanted.Scopes = append(wanted.Scopes, "read:everything") }},
		"a service account": {by: owner, expected: "unavailable.not_built",
			change: func(wanted *agents.Terms) { wanted.Account = "sa-01h2xcejqtf2nbrexx3vqjhp46" }},
	} {
		bench, wanted := newBench(t), terms()
		bench.entitled = []agents.Action{test.entitled}
		if test.change != nil {
			test.change(&wanted)
		}
		made, err := bench.Create(t.Context(), book{bench}, as(test.by), wanted)
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && len(bench.kept)+len(bench.happened) != 0 {
			t.Errorf("%s: kept %v, recorded %v", name, bench.kept, bench.happened)
		}
		if err == nil && !isNew(made) {
			t.Errorf("%s: made %+v", name, made)
		}
	}
}

// isNew reports whether somebody has to review an agent before anything can be done with it.
func isNew(made agents.Definition) bool {
	return made.ID.IsAgent() && made.State == agents.Draft && made.Revision == 1 && made.Owner == owner &&
		!made.Qualification.After(time.Now()) && made.Oversight.IsZero()
}

func TestWhoChangesAnAgent(t *testing.T) {
	stop, begin := agents.Change{State: agents.Suspended}, agents.Change{State: agents.Active}
	rename, retire := agents.Change{Name: "travel"}, agents.Change{State: agents.Retired}
	handOver, both := agents.Change{Owner: other}, agents.Change{State: agents.Suspended, Name: "travel"}
	for name, test := range map[string]struct {
		by       wire.Pseudonym
		entitled agents.Action
		wanted   agents.Change
		expected string
	}{
		"the owner renames it":                {owner, "", rename, ""},
		"the owner hands it over":             {owner, "", handOver, ""},
		"the owner ends it":                   {owner, "", retire, ""},
		"the responsible person stops it":     {overseer, "", stop, ""},
		"the responsible person lets it work": {overseer, "", begin, ""},
		"the responsible person renames it":   {overseer, "", rename, "denied"},
		"the responsible person ends it":      {overseer, "", retire, "denied"},
		"both at once":                        {overseer, "", both, "denied"},
		"an administrator renames it":         {other, agents.Manage, rename, ""},
		"an administrator ends it":            {other, agents.Manage, retire, ""},
		"an administrator hands it over":      {other, agents.Manage, handOver, "forbidden.denied"},
		"somebody else":                       {other, agents.Read, stop, "denied"},
	} {
		bench := newBench(t)
		bench.keep()
		bench.entitled = []agents.Action{test.entitled}
		if _, err := bench.change(test.by, test.wanted); said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		changed := bench.kept[agent].Revision > 3
		if changed != (len(bench.happened) > 0) || changed && test.expected != "" {
			t.Errorf("%s: kept %+v, recorded %v", name, bench.kept[agent], bench.happened)
		}
	}
}

func TestSomebodyWhoMayNotSeeAnAgentDoesNotLearnOfIt(t *testing.T) {
	bench := newBench(t)
	bench.keep(func(kept *agents.Definition) { kept.State = agents.Draft })
	wanted, basis := agents.Change{Name: "travel"}, agents.Basis{Agent: agent, Revision: 3}
	elsewhere := agents.Person{ID: owner, Area: "trade"}
	for name, by := range map[string]agents.Person{"no right": as(other), "another area": elsewhere} {
		if _, err := bench.Change(t.Context(), book{bench}, by, basis, wanted); said(err) != "invalid.not_found" {
			t.Errorf("%s: %v", name, err)
		}
	}
	basis.Agent = "a-01h2xcejqtf2nbrexx3vqjhp49"
	if _, err := bench.Change(t.Context(), book{bench}, as(owner), basis, wanted); said(err) != "invalid.not_found" {
		t.Errorf("no agent: %v", err)
	}
	bench.silent, basis.Agent = true, agent
	if _, err := bench.Change(t.Context(), book{bench}, as(other), basis, wanted); said(err) != errSilent.Error() {
		t.Errorf("without K03: %v", err)
	}
}

func TestOnWhichStateAChangeBuilds(t *testing.T) {
	for name, test := range map[string]struct {
		state    agents.State
		revision int64
		wanted   agents.Change
		expected string
		happened string
	}{
		"rename":              {agents.Active, 3, agents.Change{Name: "travel"}, "", "changed"},
		"nothing new":         {agents.Active, 3, agents.Change{Name: "travel-costs"}, "", ""},
		"already at work":     {agents.Active, 3, agents.Change{State: agents.Active}, "", ""},
		"stop":                {agents.Active, 3, agents.Change{State: agents.Suspended}, "", "suspended"},
		"begin":               {agents.Draft, 3, agents.Change{State: agents.Active}, "", "activated"},
		"begin again":         {agents.Suspended, 3, agents.Change{State: agents.Active}, "", "activated"},
		"end a draft":         {agents.Draft, 3, agents.Change{State: agents.Retired}, "", "retired"},
		"stop a draft":        {agents.Draft, 3, agents.Change{State: agents.Suspended}, "conflict.state", ""},
		"after the end":       {agents.Retired, 3, agents.Change{State: agents.Active}, "conflict.state", ""},
		"an older revision":   {agents.Active, 2, agents.Change{Name: "travel"}, "conflict.changed_meanwhile", ""},
		"revision of a guess": {agents.Active, 4, agents.Change{Name: "travel"}, "conflict.changed_meanwhile", ""},
	} {
		bench := newBench(t)
		bench.keep(func(kept *agents.Definition) { kept.State = test.state })
		changed, err := bench.Change(t.Context(), book{bench}, as(owner),
			agents.Basis{Agent: agent, Revision: test.revision}, test.wanted)
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		var expected []string
		if test.happened != "" {
			expected = []string{test.happened}
		}
		if !slices.Equal(bench.happened, expected) {
			t.Errorf("%s: recorded %v", name, bench.happened)
		}
		if err == nil && test.wanted.State != "" && changed.State != test.wanted.State {
			t.Errorf("%s: the agent is %s", name, changed.State)
		}
	}
}

func TestWhatAnAgentNeedsToWork(t *testing.T) {
	past := wire.At(time.Now().Add(-time.Minute))
	for name, test := range map[string]struct {
		change   func(*agents.Definition, *agents.Admission)
		expected string
	}{
		"everything": {func(*agents.Definition, *agents.Admission) {}, ""},
		"an open running time": {
			func(_ *agents.Definition, says *agents.Admission) { says.MaxRuntime = 0 }, ""},
		"no entry": {
			func(kept *agents.Definition, _ *agents.Admission) { kept.Entry = "" }, "conflict.state"},
		"nobody admits it": {
			func(_ *agents.Definition, says *agents.Admission) { says.Admitted = false }, "conflict.state"},
		"an organisational one": {
			func(_ *agents.Definition, says *agents.Admission) { says.Organisational = true }, "conflict.state"},
		"admitted for less": {
			func(_ *agents.Definition, says *agents.Admission) { says.Ceiling = agents.Assist }, "invalid.agent"},
		"admitted for less time": {
			func(_ *agents.Definition, says *agents.Admission) { says.MaxRuntime /= 4 }, "invalid.agent"},
		"nobody oversees it": {
			func(kept *agents.Definition, _ *agents.Admission) { kept.Responsible = gone }, "invalid.agent"},
		"nobody owns it": {
			func(kept *agents.Definition, _ *agents.Admission) { kept.Owner = gone }, "invalid.agent"},
		"nobody has reviewed who oversees it": {
			func(kept *agents.Definition, _ *agents.Admission) { kept.Qualification = past }, "conflict.state"},
		"nobody has reviewed its work": {
			func(kept *agents.Definition, _ *agents.Admission) { kept.Oversight = past }, "conflict.state"},
	} {
		bench := newBench(t)
		bench.entitled = []agents.Action{agents.Manage}
		bench.keep(func(kept *agents.Definition) {
			kept.State, kept.Oversight = agents.Suspended, wire.Timestamp{}
			test.change(kept, &bench.admission)
		})
		changed, err := bench.change(other, agents.Change{State: agents.Active})
		if said(err) != test.expected {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil && time.Until(changed.Oversight.Time).Round(time.Hour) != 90*day {
			t.Errorf("%s: the first review of its work is due at %s", name, changed.Oversight)
		}
	}
}

func TestWithoutTheRegistryNoAgentBegins(t *testing.T) {
	bench := newBench(t)
	bench.keep(func(kept *agents.Definition) { kept.State = agents.Suspended })
	bench.silent = true
	if _, err := bench.change(owner, agents.Change{State: agents.Active}); said(err) != errSilent.Error() {
		t.Errorf("the agent works: %v", err)
	}
	if _, err := bench.change(owner, agents.Change{State: agents.Retired}); err != nil {
		t.Errorf("the owner cannot end it: %v", err)
	}
}

func TestAnAgentAtWorkStaysWithinItsLimits(t *testing.T) {
	bench := newBench(t)
	bench.keep(func(kept *agents.Definition) { kept.Ceiling = agents.Unattended })
	if _, err := bench.change(owner, agents.Change{Name: "travel"}); said(err) != "invalid.agent" {
		t.Errorf("the agent goes further than the registry admits it: %v", err)
	}
	changed, err := bench.change(owner, agents.Change{Ceiling: agents.Assist})
	if err != nil || changed.Ceiling != agents.Assist {
		t.Errorf("less is always possible: %+v, %v", changed, err)
	}
	longer := wire.Duration(3 * time.Hour)
	if _, err := bench.change(owner, agents.Change{MaxRuntime: &longer}); said(err) != "invalid.agent" {
		t.Errorf("the agent runs longer than the registry admits it: %v", err)
	}
	changed, err = bench.change(owner, agents.Change{Scopes: []string{"read:space/all"}})
	if err != nil || !slices.Equal(changed.Scopes, []string{"read:space/all"}) {
		t.Errorf("other scopes: %+v, %v", changed, err)
	}
}

func TestSomebodyNewHasToShowThatTheyCan(t *testing.T) {
	for name, test := range map[string]struct {
		before, after time.Duration
		wanted        agents.Change
	}{
		"a new responsible person": {40 * day, 3 * day, agents.Change{Responsible: other}},
		"soon anyway":              {2 * day, 2 * day, agents.Change{Responsible: other}},
		"a new owner":              {40 * day, 40 * day, agents.Change{Owner: other}},
		"the same person":          {40 * day, 40 * day, agents.Change{Responsible: overseer, Name: "travel"}},
	} {
		bench := newBench(t)
		bench.keep(func(kept *agents.Definition) { kept.Qualification = wire.At(time.Now().Add(test.before)) })
		changed, err := bench.change(owner, test.wanted)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if due := time.Until(changed.Qualification.Time).Round(time.Hour); due != test.after {
			t.Errorf("%s: the review is due in %s", name, due)
		}
	}
	bench := newBench(t)
	bench.keep()
	if _, err := bench.change(owner, agents.Change{Responsible: gone}); said(err) != "invalid.agent" {
		t.Errorf("somebody who is not there oversees an agent: %v", err)
	}
}
