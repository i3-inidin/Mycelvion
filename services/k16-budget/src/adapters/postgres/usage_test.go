package postgres_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// parts writes the usage of the area sales from 14 January on, as a report by an attribute gets it.
func (s *stage) parts(by reports.Attribute, until time.Time) (lines []string) {
	s.t.Helper()
	rules := reports.Rules{Calendar: s.Calendar, Least: s.Least}
	from := time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)
	report, err := rules.About("sales", by, from, until, s.now())
	if err != nil {
		s.t.Fatal(err)
	}
	found, err := s.Usage(s.t.Context(), report)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, part := range found {
		lines = append(lines, fmt.Sprintf("%d %v %s%s%s %v: %d for %d, %d and %d",
			part.Span, part.Groups, part.Task, part.Model, part.Agent, part.People,
			part.Cost/money.Cents(1), part.Calls, part.Input, part.Output))
	}
	return lines
}

// A report gets sums, divided only by what it needs, and no more people than a row has to have.
func TestUsageForReports(t *testing.T) {
	s := open(t)
	s.budget(budgets.Group, "g-field", 1000)
	for _, person := range []wire.Pseudonym{anna, ben, cleo, "p-dana"} {
		s.uses(person, 4)
	}
	elsewhere := s.wish(anna, 9)
	elsewhere.Costs.Area = "works"
	if _, err := s.ask(elsewhere, string(elsewhere.ID)); err != nil {
		t.Fatal(err)
	}
	s.commits(elsewhere.ID, 9)
	// In Tallinn, days begin at 22:00 UTC.
	next := time.Date(2026, 1, 14, 22, 0, 0, 0, time.UTC)
	february := time.Date(2026, 1, 31, 22, 0, 0, 0, time.UTC)
	s.set(next)
	s.uses(anna, 1)
	s.set(february)
	s.uses(ben, 2)
	for by, wanted := range map[reports.Attribute]string{
		reports.Area:  "[0 []  [p-anna p-ben p-cleo]: 19 for 6, 60 and 30]",
		reports.Task:  "[0 [] answer [p-anna p-ben p-cleo]: 19 for 6, 60 and 30]",
		reports.Model: "[0 [] small [p-anna p-ben p-cleo]: 19 for 6, 60 and 30]",
		reports.Agent: "[0 []  [p-anna p-ben p-cleo]: 19 for 6, 60 and 30]",
		reports.Group: "[0 []  [p-cleo p-dana]: 8 for 2, 20 and 10 0 [g-field]  [p-anna p-ben]: 11 for 4, 40 and 20]",
		reports.Focus: "[0 [] answer [p-cleo p-dana]: 8 for 2, 20 and 10 0 [g-field] answer [p-anna p-ben]: " +
			"9 for 3, 30 and 15 1 [g-field] answer [p-ben]: 2 for 1, 10 and 5]",
		reports.Day: "[0 []  [p-anna p-ben p-cleo]: 16 for 4, 40 and 20 1 []  [p-anna]: 1 for 1, 10 and 5 " +
			"18 []  [p-ben]: 2 for 1, 10 and 5]",
	} {
		if found := fmt.Sprint(s.parts(by, february.Add(time.Hour))); found != wanted {
			t.Errorf("by %s:\n%s\ninstead of\n%s", by, found, wanted)
		}
	}
	first := fmt.Sprint(s.parts(reports.Area, next))
	if first != "[0 []  [p-anna p-ben p-cleo]: 16 for 4, 40 and 20]" {
		t.Errorf("only the first day: %s", first)
	}
}
