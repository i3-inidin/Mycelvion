package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// without is a request that names no key, so every one is carried out.
var without = &server.Request{}

// proof proves every change, unless the test lets it fail.
func proof[T any](s *stage) func(ctx context.Context, changed T) (*server.Answer, error) {
	return func(context.Context, T) (*server.Answer, error) { return server.Empty(http.StatusNoContent), s.failure }
}

// create sets a budget of the area sales for a month and returns its identifier.
func (s *stage) create(scope budgets.Scope, subject string, cents int64, hard bool) (wire.ID, error) {
	made := budgets.Budget{
		ID: wire.NewID(), Area: "sales", Scope: scope, Subject: subject, Amount: money.Cents(cents),
		Period: periods.Month, Hard: hard, Thresholds: []int{80, 100},
	}
	_, err := s.CreateBudget(s.t.Context(), without, made, proof[budgets.Budget](s))
	return made.ID, err
}

// changes gives a budget another amount.
func (s *stage) changes(id wire.ID, cents int64) {
	s.t.Helper()
	amount := money.Cents(cents)
	change := budgets.Change{Area: "sales", ID: id, Amount: &amount}
	if _, err := s.ChangeBudget(s.t.Context(), without, change, proof[budgets.Budget](s)); err != nil {
		s.t.Errorf("the amount %d: %v", cents, err)
	}
}

// Two budgets for the same would be two answers to one question, and nobody changes the budget of
// another area.
func TestBudgetsThatCannotBe(t *testing.T) {
	s := open(t)
	refusing, err := s.create(budgets.Area, "sales", 100, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.create(budgets.Area, "sales", 200, true); !errors.Is(err, budgets.ErrExists) {
		t.Errorf("a second budget: %v", err)
	}
	reporting, err := s.create(budgets.Area, "sales", 200, false)
	if err != nil {
		t.Errorf("a soft budget beside the hard one: %v", err)
	}
	hard := true
	for name, test := range map[string]struct {
		change budgets.Change
		wanted error
	}{
		"like the other one": {budgets.Change{Area: "sales", ID: reporting, Hard: &hard}, budgets.ErrExists},
		"of another area":    {budgets.Change{Area: "works", ID: refusing}, budgets.ErrUnknown},
		"that is not there":  {budgets.Change{Area: "sales", ID: wire.NewID()}, budgets.ErrUnknown},
	} {
		_, err := s.ChangeBudget(t.Context(), without, test.change, proof[budgets.Budget](s))
		if !errors.Is(err, test.wanted) {
			t.Errorf("a budget %s: %v", name, err)
		}
	}
	_, err = s.DeleteBudget(t.Context(), without, "works", refusing, proof[budgets.Budget](s))
	if !errors.Is(err, budgets.ErrUnknown) {
		t.Errorf("deleted from another area: %v", err)
	}
}

// What is used stays when the amount changes, so others hear at once what is reached now.
func TestAChangedAmountCountsAtOnce(t *testing.T) {
	s := open(t)
	budget := s.budget(budgets.Area, "sales", 100)
	s.uses(anna, 70)
	s.expect()
	s.changes(budget, 80)
	s.expect("area 80")
	s.changes(budget, 60)
	s.expect("area 100", "area exhausted")
	s.refuses(anna, 1)
	s.changes(budget, 200)
	s.expect()
	s.reserves(anna, 130)
	s.refuses(anna, 1)
	s.expect("area exhausted")
	s.counts(budget, 70, 130)
}

// A deleted budget restricts nothing any more. The calls that run then end as always.
func TestADeletedBudget(t *testing.T) {
	s := open(t)
	budget := s.budget(budgets.Area, "sales", 100)
	running := s.reserves(anna, 100)
	if _, err := s.DeleteBudget(t.Context(), without, "sales", budget, proof[budgets.Budget](s)); err != nil {
		t.Fatal(err)
	}
	s.reserves(anna, 1000)
	s.commits(running, 90)
	var counters, cost int64
	s.query("SELECT count(*), (SELECT sum(cost)::bigint FROM usage) FROM counter", nil, &counters, &cost)
	if counters != 0 || cost != int64(money.Cents(90)) {
		t.Errorf("%d counters and a cost of %d steps are left", counters, cost)
	}
}

// A change that is not in the evidence chain has not taken place.
func TestNoProofNoChange(t *testing.T) {
	s := open(t)
	budget, limit := s.budget(budgets.Area, "sales", 100), s.limit("mail.day", 1, periods.Day)
	s.failure = errors.New("K13 is down")
	amount := money.Cents(1)
	_, created := s.create(budgets.Area, "sales", 5, false)
	_, changed := s.ChangeBudget(t.Context(), without,
		budgets.Change{Area: "sales", ID: budget, Amount: &amount}, proof[budgets.Budget](s))
	_, deleted := s.DeleteBudget(t.Context(), without, "sales", budget, proof[budgets.Budget](s))
	_, raised := s.ChangeLimit(t.Context(), without,
		limits.Change{Area: "sales", ID: limit, Maximum: 5}, proof[limits.Limit](s))
	_, dropped := s.DeleteLimit(t.Context(), without, "sales", limit, proof[limits.Limit](s))
	for index, err := range []error{created, changed, deleted, raised, dropped} {
		if !errors.Is(err, s.failure) {
			t.Errorf("change %d without proof: %v", index+1, err)
		}
	}
	found, err := s.BudgetsIn(t.Context(), "sales")
	if err != nil || len(found) != 1 || found[0].Amount != money.Cents(100) {
		t.Errorf("the budgets are %+v, %v", found, err)
	}
	defined, err := s.LimitsIn(t.Context(), "sales")
	if err != nil || len(defined) != 1 || defined[0].Maximum != 1 {
		t.Errorf("the limits are %+v, %v", defined, err)
	}
}

// Whoever reads a list gets the sums of everybody, and a person asking for themselves only their own.
// Who is behind an amount decides later whether it is shown.
func TestWhatCountsInTheBudgets(t *testing.T) {
	s := open(t)
	s.budget(budgets.Area, "sales", 100)
	s.budget(budgets.Group, "g-field", 40)
	s.budget(budgets.User, "group:g-field", 30)
	s.budget(budgets.Group, "g-all", 40)
	s.uses(anna, 10)
	s.uses(ben, 25)
	s.uses(cleo, 5)
	s.reserves(anna, 3)
	s.reserves(ben, 1)
	s.refuses(ben, 5)
	everybody, err := s.BudgetsIn(t.Context(), "sales")
	if err != nil {
		t.Fatal(err)
	}
	compare(t, everybody, "area sales: 40 used, 4 reserved, exhausted false, 0 people",
		"group g-all: 25 used, 1 reserved, exhausted false, 1 people",
		"group g-field: 35 used, 4 reserved, exhausted true, 2 people",
		"user group:g-field: 0 used, 0 reserved, exhausted false, 0 people")
	own, err := s.BudgetsOf(t.Context(), budgets.Attribution{Area: "sales", Principal: anna})
	if err != nil {
		t.Fatal(err)
	}
	compare(t, own, "area sales: 10 used, 3 reserved, exhausted false, 0 people",
		"group g-field: 10 used, 3 reserved, exhausted true, 2 people",
		"user group:g-field: 10 used, 3 reserved, exhausted false, 0 people")
	if elsewhere, err := s.BudgetsIn(t.Context(), "works"); err != nil || len(elsewhere) > 0 {
		t.Errorf("another area has %+v, %v", elsewhere, err)
	}
}

// compare compares budgets with their expected counts in cents, whatever their order.
func compare(t *testing.T, states []budgets.State, wanted ...string) {
	t.Helper()
	found := make([]string, len(states))
	for index, state := range states {
		found[index] = fmt.Sprintf("%s %s: %d used, %d reserved, exhausted %t, %d people", state.Scope, state.Subject,
			state.Count.Used/money.Cents(1), state.Count.Reserved/money.Cents(1), state.Count.Exhausted,
			len(state.Count.People))
	}
	if slices.Sort(found); !slices.Equal(found, wanted) {
		t.Errorf("the budgets have\n%s\ninstead of\n%s", strings.Join(found, "\n"), strings.Join(wanted, "\n"))
	}
}

// Limits have one name in an area, and a new maximum counts for what is used already.
func TestDefinitionsOfLimits(t *testing.T) {
	s := open(t)
	mail := limits.Limit{
		ID: wire.NewID(), Area: "sales", Name: "mail.recipient-day", Unit: limits.Count, Maximum: 2,
		Period: periods.Day, Key: []limits.Key{limits.Principal, limits.Recipient},
	}
	if _, err := s.CreateLimit(t.Context(), without, mail, proof[limits.Limit](s)); err != nil {
		t.Fatal(err)
	}
	second := mail
	second.ID = wire.NewID()
	_, err := s.CreateLimit(t.Context(), without, second, proof[limits.Limit](s))
	if !errors.Is(err, limits.ErrExists) {
		t.Errorf("a second limit with the name: %v", err)
	}
	once := map[string]int64{mail.Name: 1}
	s.allows(once, "dana@example.org")
	change := limits.Change{Area: "sales", ID: mail.ID, Maximum: 1}
	if _, err := s.ChangeLimit(t.Context(), without, change, proof[limits.Limit](s)); err != nil {
		t.Fatal(err)
	}
	s.denies(once, []string{"dana@example.org"}, mail.Name)
	found, err := s.LimitsIn(t.Context(), "sales")
	if err != nil || len(found) != 1 || found[0].Maximum != 1 || !slices.Equal(found[0].Key, mail.Key) {
		t.Errorf("the limits are %+v, %v", found, err)
	}
	_, err = s.DeleteLimit(t.Context(), without, "works", mail.ID, proof[limits.Limit](s))
	if !errors.Is(err, limits.ErrUnknown) {
		t.Errorf("deleted from another area: %v", err)
	}
	if _, err := s.DeleteLimit(t.Context(), without, "sales", mail.ID, proof[limits.Limit](s)); err != nil {
		t.Error(err)
	}
	s.denies(once, []string{"dana@example.org"}, mail.Name)
}
