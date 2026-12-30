package budgets_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
)

// anna is a person whose agent works in the area sales.
var anna = budgets.Attribution{
	Area: "sales", Principal: "p-anna", Agent: "a-offers", Groups: []string{"g-field", "g-all"},
}

// of returns a hard budget of the area sales over 100 cents.
func of(scope budgets.Scope, subject string) budgets.Budget {
	return budgets.Budget{
		Area: "sales", Scope: scope, Subject: subject, Amount: money.Cents(100), Hard: true, Thresholds: []int{80, 100},
	}
}

// Each scope finds its own costs; only user budgets have a counter per person.
func TestWhereCostsCount(t *testing.T) {
	alone := anna
	alone.Agent, alone.Groups = "", nil
	elsewhere := anna
	elsewhere.Area = "finance"
	for name, test := range map[string]struct {
		budget  budgets.Budget
		costs   budgets.Attribution
		member  string
		applies bool
	}{
		"area":                     {of(budgets.Area, "sales"), anna, "", true},
		"another area":             {of(budgets.Area, "sales"), elsewhere, "", false},
		"group":                    {of(budgets.Group, "g-field"), anna, "", true},
		"another group":            {of(budgets.Group, "g-lab"), anna, "", false},
		"own budget":               {of(budgets.User, "p-anna"), anna, "p-anna", true},
		"budget of another person": {of(budgets.User, "p-ben"), anna, "p-anna", false},
		"budget for each member":   {of(budgets.User, "group:g-all"), anna, "p-anna", true},
		"for each other member":    {of(budgets.User, "group:g-lab"), anna, "p-anna", false},
		"agent":                    {of(budgets.Agent, "a-offers"), anna, "", true},
		"another agent":            {of(budgets.Agent, "a-tickets"), anna, "", false},
		"no agent":                 {of(budgets.Agent, ""), alone, "", false},
		"no groups":                {of(budgets.Group, "g-field"), alone, "", false},
	} {
		member, applies := test.budget.Counts(test.costs)
		if applies != test.applies || applies && member != test.member {
			t.Errorf("%s: %q, %t", name, member, applies)
		}
	}
}

// Only for these groups does a person's membership matter.
func TestGroupsWithABudget(t *testing.T) {
	found := budgets.GroupsOf([]budgets.Budget{
		of(budgets.Area, "sales"), of(budgets.Group, "g-field"), of(budgets.User, "group:g-all"),
		of(budgets.User, "p-anna"), of(budgets.User, "group:g-field"), of(budgets.Agent, "a-offers"),
	})
	if !slices.Equal(found, []string{"g-field", "g-all"}) {
		t.Errorf("groups with a budget are %v", found)
	}
}

// What is used is shown unless it says something about single people.
func TestWhoMaySeeAnAmount(t *testing.T) {
	few := budgets.Count{People: []string{"p-anna", "p-ben"}}
	enough := budgets.Count{People: []string{"p-anna", "p-ben", "p-cleo"}}
	for scope, shown := range map[budgets.Scope][2]bool{
		budgets.Area: {true, true}, budgets.Group: {false, true},
		budgets.Agent: {false, true}, budgets.User: {false, false},
	} {
		budget := of(scope, "x")
		if found := [2]bool{budget.Shows(few, 3), budget.Shows(enough, 3)}; found != shown {
			t.Errorf("budget of the scope %s: %v", scope, found)
		}
	}
}

// Used, reserved and new amount together have to stay within a hard budget.
func TestRoom(t *testing.T) {
	count := budgets.Count{Used: money.Cents(60), Reserved: money.Cents(30)}
	hard := of(budgets.Area, "sales")
	soft := hard
	soft.Hard = false
	if !hard.Fits(count, money.Cents(10)) || hard.Fits(count, money.Cents(10)+1) {
		t.Error("a hard budget does not end at its amount")
	}
	if !soft.Fits(count, money.Cents(1000)) {
		t.Error("a soft budget refuses")
	}
	if full := (budgets.Count{Used: money.Cents(100)}); !hard.Fits(full, 0) || hard.Fits(full, 1) {
		t.Error("a call without costs does not fit into a full budget, or one with costs does")
	}
}

// A threshold is announced once; after a change of the amount only what is still true stays.
func TestWhatOthersHear(t *testing.T) {
	budget := of(budgets.Area, "sales")
	count := budgets.Count{Used: money.Cents(80)}
	if reached := budget.Reached(count); !slices.Equal(reached, []int{80}) || budget.IsExhausted(count) {
		t.Fatalf("at 80 of 100 cents: %v", reached)
	}
	count = budgets.Count{Used: money.Cents(130), Announced: []int{80}}
	if reached := budget.Reached(count); !slices.Equal(reached, []int{100}) || !budget.IsExhausted(count) {
		t.Fatalf("at 130 of 100 cents: %v", reached)
	}
	count.Announced, count.Exhausted = []int{80, 100}, true
	budget.Amount = money.Cents(150)
	count = budget.Adjust(count)
	if !slices.Equal(count.Announced, []int{80}) || count.Exhausted || budget.IsExhausted(count) {
		t.Errorf("after the amount was raised: %+v", count)
	}
	if reached := of(budgets.Area, "sales").Reached(budgets.Count{}); len(reached) > 0 {
		t.Errorf("without any costs %v are reached", reached)
	}
}
