// Tests of counting runs for the reports.

package postgres_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

// counts returns the rows for the area sales on the day of these tests as a text.
func (s *stage) counts(by string, most int) string {
	s.t.Helper()
	period, err := reports.Days("2026-01-14", "2026-01-14")
	if err != nil {
		s.t.Fatal(err)
	}
	rows, err := s.Rows(s.t.Context(), "sales", by, period, most)
	if err != nil {
		s.t.Fatal(err)
	}
	said := []string{}
	for _, row := range rows {
		said = append(said, fmt.Sprintf("%s %d, %v %v", row.Value, row.Runs, row.Personal, row.People))
	}
	slices.Sort(said)
	return strings.Join(said, "; ")
}

func TestWhichRunsCount(t *testing.T) {
	made := open(t)
	if _, err := made.AddHashKey(t.Context(), people.During("legal", noon), sealed("key")); err != nil {
		t.Fatal(err)
	}
	first, again := record("anna", "first"), record("anna", "again")
	again.Sender, again.Run = "k06", first.Run
	made.add(first, true)
	made.add(again, true)
	for index, change := range []func(*runs.Kept){
		func(kept *runs.Kept) { kept.Sender = "k09" },
		func(kept *runs.Kept) { kept.Recorded = noon.AddDate(0, 0, 1) },
		func(kept *runs.Kept) { kept.Recorded = noon.AddDate(0, 0, -1) },
		func(kept *runs.Kept) { kept.Period = people.During("legal", noon) },
	} {
		other := record("ben", strconv.Itoa(index))
		change(&other)
		made.add(other, true)
	}
	if got := made.counts(reports.Outcome, 9); got != "answered 1, true [2026/616e6e61]" {
		t.Errorf("counted: %s", got)
	}
}

func TestWhatRunsAreCountedBy(t *testing.T) {
	made := open(t)
	first, second, service := record("anna", "one"), record("ben", "two"), record("robot", "three")
	service.Personal, service.Parts = false, service.Parts[:1]
	for _, kept := range []runs.Kept{first, second, service} {
		made.add(kept, true)
	}
	made.rate(first.ID, "first", "wrong", 2)
	made.rate(first.ID, "second", "helpful", 3)
	for by, wanted := range map[string]string{
		reports.Outcome:  "answered 2, true [2026/616e6e61 2026/62656e]; unknown 1, false []",
		reports.Source:   "graph 3, true [2026/616e6e61 2026/62656e]",
		reports.Feedback: "helpful 1, true [2026/616e6e61]",
	} {
		if got := made.counts(by, 9); got != wanted {
			t.Errorf("by %s: %s", by, got)
		}
	}
	if got := made.counts(reports.Source, 1); got != "graph 3, true [2026/616e6e61]" {
		t.Errorf("with one person at most: %s", got)
	}
}
