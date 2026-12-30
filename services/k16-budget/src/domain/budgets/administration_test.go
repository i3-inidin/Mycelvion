package budgets_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
)

const (
	person  = "p-01h2xcejqtf2nbrexx3vqjhp41"
	agent   = "a-01h2xcejqtf2nbrexx3vqjhp41"
	account = "sa-01h2xcejqtf2nbrexx3vqjhp41"
)

// A budget in which nothing can count would look as if it limited something.
func TestSubjectsOfAScope(t *testing.T) {
	for scope, subjects := range map[budgets.Scope]struct{ fit, unfit []string }{
		budgets.Area:  {[]string{"sales"}, []string{"works", person}},
		budgets.Group: {[]string{"g-field"}, nil},
		budgets.User:  {[]string{person, account, "s-k09", "group:g-field"}, []string{agent, "group:", "Anna"}},
		budgets.Agent: {[]string{agent}, []string{person, "offers"}},
	} {
		for _, subject := range subjects.fit {
			if err := of(scope, subject).Check(); err != nil {
				t.Errorf("%s %s: %v", scope, subject, err)
			}
		}
		for _, subject := range subjects.unfit {
			if err := of(scope, subject).Check(); !errors.Is(err, budgets.ErrSubject) {
				t.Errorf("%s %s: %v", scope, subject, err)
			}
		}
	}
}

// More than a budget can be used, when calls cost more than they were estimated to.
func TestShare(t *testing.T) {
	for _, test := range []struct {
		amount, used money.Amount
		wanted       float64
	}{
		{money.Cents(100), 0, 0}, {money.Cents(100), money.Cents(95), 0.95},
		{money.Cents(100), money.Cents(125), 1.25}, {0, 0, 1},
	} {
		state := budgets.State{Budget: of(budgets.Area, "sales"), Count: budgets.Count{Used: test.used}}
		state.Amount = test.amount
		if share := state.Share(); share != test.wanted {
			t.Errorf("%d of %d: %g instead of %g", test.used, test.amount, share, test.wanted)
		}
	}
}

// A change touches only what it names; an empty list of thresholds is a list.
func TestChanges(t *testing.T) {
	before, amount, hard := of(budgets.Area, "sales"), money.Cents(50), false
	if after := (budgets.Change{Amount: &amount}).Apply(before); after.Amount != amount || !after.Hard ||
		len(after.Thresholds) != 2 {
		t.Errorf("after a change of the amount: %+v", after)
	}
	after := budgets.Change{Hard: &hard, Thresholds: []int{}}.Apply(before)
	if after.Amount != before.Amount || after.Kind() != "soft" || len(after.Thresholds) > 0 {
		t.Errorf("after a change of the kind: %+v", after)
	}
	if !slices.Equal(before.Thresholds, []int{80, 100}) || before.Kind() != "hard" {
		t.Errorf("the budget before is %+v", before)
	}
}
