package agents_test

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

func TestWhoSeesAnAgent(t *testing.T) {
	trade := agents.Person{ID: owner, Area: "trade"}
	for name, test := range map[string]struct {
		by       *agents.Person
		state    agents.State
		entitled agents.Action
		expected string
		asked    int
	}{
		"everybody sees one at work":     {new(as(other)), agents.Active, "", "", 0},
		"the owner sees a draft":         {new(as(owner)), agents.Draft, "", "", 0},
		"who oversees it sees a draft":   {new(as(overseer)), agents.Draft, "", "", 0},
		"others do not see a draft":      {new(as(other)), agents.Draft, "", "invalid.not_found", 1},
		"but K03 can let them":           {new(as(other)), agents.Suspended, agents.Read, "", 1},
		"nobody sees another area":       {&trade, agents.Active, agents.Read, "invalid.not_found", 0},
		"a component on its own account": {nil, agents.Retired, "", "", 0},
	} {
		bench := newBench(t)
		bench.keep(func(kept *agents.Definition) { kept.State = test.state })
		bench.entitled = []agents.Action{test.entitled}
		found, err := bench.Agent(t.Context(), test.by, agent)
		if said(err) != test.expected || (err == nil) != (found != nil) || len(bench.asked) != test.asked {
			t.Errorf("%s: %+v, %v after %v", name, found, err, bench.asked)
		}
	}
	bench := newBench(t)
	if _, err := bench.Agent(t.Context(), nil, agent); said(err) != "invalid.not_found" {
		t.Errorf("no agent: %v", err)
	}
	bench.keep(func(kept *agents.Definition) { kept.State = agents.Draft })
	bench.silent = true
	if _, err := bench.Agent(t.Context(), new(as(other)), agent); said(err) != errSilent.Error() {
		t.Errorf("without K03: %v", err)
	}
}

func TestAListingAsksK03OnlyWhenSomethingIsHidden(t *testing.T) {
	bench := newBench(t)
	bench.keep()
	list := func() ([]agents.Definition, error) {
		return bench.List(t.Context(), as(other), agents.Filter{Limit: 100})
	}
	if found, err := list(); err != nil || len(found) != 1 || len(bench.asked) != 0 {
		t.Errorf("everything is at work: %v, %v after %v", found, err, bench.asked)
	}
	bench.keep(func(kept *agents.Definition) { kept.State = agents.Draft })
	found, err := list()
	if err != nil || len(found) != 0 || !slices.Equal(bench.asked, []string{"identity.read in works"}) {
		t.Errorf("a draft of somebody else: %v, %v after %v", found, err, bench.asked)
	}
	bench.entitled = []agents.Action{agents.Read}
	if found, err := list(); err != nil || len(found) != 1 {
		t.Errorf("K03 lets them read: %v, %v", found, err)
	}
	bench.silent = true
	if _, err := list(); said(err) != errSilent.Error() {
		t.Errorf("a listing without K03 does not say that something is missing: %v", err)
	}
}

func TestWhatADecisionLearnsAboutAnAgent(t *testing.T) {
	past := wire.At(time.Now().Add(-time.Minute))
	for name, test := range map[string]struct {
		change  func(*agents.Definition)
		blocked []string
	}{
		"nothing": {func(*agents.Definition) {}, []string{}},
		"the owner is gone": {func(kept *agents.Definition) { kept.Owner = gone },
			[]string{"responsible_inactive"}},
		"nobody oversees it": {func(kept *agents.Definition) { kept.Responsible = gone },
			[]string{"responsible_inactive"}},
		"a missed review": {func(kept *agents.Definition) { kept.Oversight = past },
			[]string{"review_overdue"}},
		"it has never worked": {func(kept *agents.Definition) { kept.Oversight = wire.Timestamp{} }, []string{}},
		"both": {func(kept *agents.Definition) { kept.Owner, kept.Qualification = gone, past },
			[]string{"responsible_inactive", "review_overdue"}},
	} {
		bench := newBench(t)
		bench.keep(func(kept *agents.Definition) { kept.Ceiling = agents.Unattended }, test.change)
		found, err := bench.Standing(t.Context(), agent)
		if err != nil || !slices.Equal(found.Blocked(), test.blocked) {
			t.Errorf("%s: %+v, %v", name, found, err)
		}
		if found.Ceiling != agents.Supervised {
			t.Errorf("%s: the agent goes further than its area: %s", name, found.Ceiling)
		}
	}
	if found, err := newBench(t).Standing(t.Context(), agent); found != nil || err != nil {
		t.Errorf("no agent: %+v, %v", found, err)
	}
}

func TestTheRulesOfAnArea(t *testing.T) {
	standard, own := agents.Standard(), agents.Rules{Ceiling: agents.Assist, Review: day}
	rest := agents.Rules{Ceiling: agents.Supervised, Review: 2 * day}
	if found := (agents.AreaRules{}).Of(works); found != standard {
		t.Errorf("without rules: %+v", found)
	}
	rules := agents.AreaRules{works: own, "": rest}
	if found := rules.Of(works); found != own {
		t.Errorf("its own rules: %+v", found)
	}
	if found := rules.Of("trade"); found != rest {
		t.Errorf("rules for the rest: %+v", found)
	}
}

func TestTheLowestAutonomyCounts(t *testing.T) {
	for _, test := range []struct{ first, second, third, expected agents.Autonomy }{
		{agents.Unattended, agents.Supervised, agents.Assist, agents.Assist},
		{agents.Assist, agents.Unattended, agents.Unattended, agents.Assist},
		{agents.Unattended, agents.Unattended, agents.Supervised, agents.Supervised},
		{agents.Unattended, "", agents.Supervised, ""},
	} {
		if found := agents.Lowest(test.first, test.second, test.third); found != test.expected {
			t.Errorf("%+v: %q", test, found)
		}
	}
	if agents.Assist.Above(agents.Assist) || !agents.Assist.Above("") {
		t.Error("a limit that nobody has set allows something")
	}
}
