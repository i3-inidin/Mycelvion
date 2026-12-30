package reports_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
)

// row counts runs of some people, who are given by their letters in 2026.
func row(value string, runs int64, people string) reports.Row {
	made := reports.Row{Task: "answer", Value: value, Runs: runs, Personal: people != ""}
	for _, letter := range people {
		made.People = append(made.People, "2026/"+string(letter))
	}
	return made
}

// erased makes the people behind a row unknown.
func erased(row reports.Row) reports.Row {
	row.People = nil
	return row
}

// shown returns what a report shows as a text.
func shown(rows ...reports.Row) string {
	var report reports.Report
	report.Fill(rows, 5)
	said := []string{}
	for _, each := range report.Rows {
		said = append(said, fmt.Sprintf("%s %d", each.Value, each.Runs))
	}
	return fmt.Sprintf("%s; other %d; withheld %v", strings.Join(said, ", "), report.Other, report.Withheld)
}

func TestNoFigureStandsForFewPeople(t *testing.T) {
	five, others := row("a", 9, "abcde"), row("b", 8, "bcdef")
	three, two := row("c", 3, "abc"), row("d", 2, "de")
	for name, each := range map[string]struct {
		rows   []reports.Row
		wanted string
	}{
		"nothing":              {nil, "; other 0; withheld false"},
		"enough everywhere":    {[]reports.Row{others, five}, "a 9, b 8; other 0; withheld false"},
		"few make enough":      {[]reports.Row{five, three, two}, "a 9; other 5; withheld false"},
		"the smallest joins":   {[]reports.Row{five, others, two}, "a 9; other 10; withheld false"},
		"the same few people":  {[]reports.Row{row("a", 3, "abcd"), row("b", 3, "abcd")}, "; other 0; withheld true"},
		"the runs of services": {[]reports.Row{row("a", 3, ""), row("b", 2, "ab")}, "a 3; other 0; withheld true"},
		"after an erasure":     {[]reports.Row{five, erased(row("b", 3, "a"))}, "; other 12; withheld false"},
	} {
		if got := shown(each.rows...); got != each.wanted {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// A person has another hash in every year, and must not count as two.
func TestAPersonCountsOnceOverAChangeOfYear(t *testing.T) {
	both := row("a", 9, "abcd")
	both.People = append(both.People, "2027/v", "2027/w", "2027/x", "2027/y")
	if got := shown(both); got != "; other 0; withheld true" {
		t.Errorf("four people in two years: %s", got)
	}
	both.People = append(both.People, "2027/z")
	if got := shown(both); got != "a 9; other 0; withheld false" {
		t.Errorf("five people in one of two years: %s", got)
	}
}

func TestTheDaysOfAReport(t *testing.T) {
	period, err := reports.Days("2026-01-01", "2026-01-31")
	if err != nil || period.Until.Sub(period.From).Hours() != 31*24 {
		t.Errorf("a month is %v, %v", period, err)
	}
	if _, err := reports.Days("2025-12-15", "2027-01-14"); err != nil {
		t.Errorf("13 months: %v", err)
	}
	for _, days := range [][2]string{
		{"2026-01-02", "2026-01-01"}, {"2025-12-15", "2027-01-15"}, {"2026-02-30", "2026-03-01"}, {"2026-02-01", "x"},
	} {
		if _, err := reports.Days(days[0], days[1]); err == nil {
			t.Errorf("%s to %s is a report", days[0], days[1])
		}
	}
}
