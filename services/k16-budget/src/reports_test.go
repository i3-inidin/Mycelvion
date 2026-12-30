// Tests of reports as K01 gets them (K16 LLD 4 and 4.2).

package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// used records a call for a cent by each of some people, now.
func (s *stage) used(groups []string, task string, persons ...string) {
	s.t.Helper()
	for _, person := range persons {
		s.execute(`INSERT INTO usage (id, at, area, principal, personal, groups, agent, task, model, cost, calls,
  input_tokens, output_tokens, run)
VALUES ($1, $2, 'default', $3, true, coalesce($4::text[], '{}'), '', $5, 'small', 10000, 1, 10, 5, $1)`,
			string(wire.NewID()), s.now(), person, groups, task)
	}
}

// january asks for a report about the first half of the month.
func january(more url.Values) client.Input {
	query := url.Values{"from": {"2026-01-01T00:00:00Z"}, "to": {"2026-01-15T00:00:00Z"}}
	for name, values := range more {
		query[name] = values
	}
	return client.Input{Query: query}
}

// Whoever may read the costs of the area gets sums with at least five people behind each.
func TestReports(t *testing.T) {
	s := start(t)
	calls := s.administrator()
	s.used([]string{"g-field"}, "answer", "p-1", "p-2", "p-3", "p-4", "p-5")
	s.used([]string{"g-field"}, "plan", "p-1", "p-2", "p-3", "p-4", "p-5", "p-6")
	s.used(nil, "extract", "p-1", "p-7")
	for by, wanted := range map[string]string{
		"area":  "[{default false 13 13 130 65}]",
		"task":  "[{plan false 6 6 60 30} {other true 7 7 70 35}]",
		"group": "[{other true 13 13 130 65}]",
		"day":   "[{2026-01-14 false 13 13 130 65}]",
	} {
		var rows []struct {
			Key    string  `json:"key"`
			Merged bool    `json:"merged"`
			Cents  float64 `json:"cost_cents"`
			Calls  int64   `json:"calls"`
			Input  int64   `json:"input_tokens"`
			Output int64   `json:"output_tokens"`
		}
		if code := s.call(calls, "usageReport", january(url.Values{"by": {by}}), &rows); code != "" {
			t.Fatalf("by %s: %q", by, code)
		}
		if found := fmt.Sprint(rows); found != wanted {
			t.Errorf("by %s: %s instead of %s", by, found, wanted)
		}
	}
	export := january(url.Values{"format": {"focus-csv"}})
	got, err := calls.Call(servicetest.Run(t), "usageReport", export, nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(got.Body), "\n")
	if len(lines) != 4 || lines[3] != "" || !strings.HasPrefix(lines[0], "BillingAccountId,BillingAccountName,") ||
		!strings.HasSuffix(lines[1], `,"[""g-field""]",plan,6,60,30`) ||
		!strings.HasSuffix(lines[2], ",[],other,7,70,35") {
		t.Errorf("the export: %q", lines)
	}
}

// A report about something that is not there any more, or that is not clear, is refused.
func TestReportsThatCannotBe(t *testing.T) {
	s := start(t)
	calls := s.administrator()
	for name, query := range map[string]url.Values{
		"without rows":           {},
		"an export with rows":    {"format": {"focus-csv"}, "by": {"task"}},
		"usage that was deleted": {"from": {"2024-12-13T00:00:00Z"}, "by": {"area"}},
		"backwards":              {"to": {"2025-12-31T00:00:00Z"}, "by": {"area"}},
	} {
		if code := s.call(calls, "usageReport", january(query), nil); code != "invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
}
