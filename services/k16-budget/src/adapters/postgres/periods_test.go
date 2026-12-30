package postgres_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// at reads a moment in UTC.
func at(t *testing.T, text string) time.Time {
	t.Helper()
	moment, err := time.Parse("2006-01-02 15:04", text)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// round does what the unit does every second.
func (s *stage) round() {
	s.t.Helper()
	if err := s.Round(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
}

// A budget is there again when the clock of the installation begins a new period, not before.
func TestABudgetIsThereAgain(t *testing.T) {
	s := open(t)
	for person, test := range map[wire.Pseudonym]struct {
		length     periods.Length
		last, next string
	}{
		"p-midnight":  {periods.Day, "2026-01-14 21:59", "2026-01-14 22:00"},
		"p-week":      {periods.Week, "2026-01-18 21:59", "2026-01-18 22:00"},
		"p-month":     {periods.Month, "2026-01-31 21:59", "2026-01-31 22:00"},
		"p-short-day": {periods.Day, "2026-03-29 20:59", "2026-03-29 21:00"},
		"p-long-day":  {periods.Day, "2026-10-25 21:59", "2026-10-25 22:00"},
	} {
		s.budget(budgets.User, string(person), 10, func(budget *budgets.Budget) { budget.Period = test.length })
		s.set(at(t, test.last))
		s.uses(person, 9)
		running := s.reserves(person, 1)
		s.refuses(person, 1)
		s.set(at(t, test.next))
		// What a call cost belongs to the period in which it was reserved.
		s.commits(running, 1)
		s.reserves(person, 10)
		s.refuses(person, 1)
	}
}

// One instance tells others that a period has begun, once; at its very first start there is no news.
func TestOthersHearThatAPeriodBegins(t *testing.T) {
	s := open(t)
	other := postgres.NewLedger(s.database, api.Catalogue, s.Rules)
	s.round()
	s.expect()
	s.set(at(t, "2026-01-14 22:00"))
	s.round()
	s.round()
	s.expect("day 2026-01-14T22:00:00Z")
	s.set(at(t, "2026-01-31 22:00"))
	if err := other.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.expect("day 2026-01-31T22:00:00Z", "week 2026-01-25T22:00:00Z", "month 2026-01-31T22:00:00Z")
	s.round()
	s.expect()
}
