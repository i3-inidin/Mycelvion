// Tests of the reports for whoever sets up the knowledge of an area (K12 LLD 4.1).

package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
)

// colleague returns one of many people.
func colleague(number int) wire.Pseudonym {
	return wire.Pseudonym(fmt.Sprintf("p-01h2xcejqtf2nbrexx3vqjhp%02d", number))
}

// reported returns a report about the day of the tests as a text.
func (s *stage) reported(calls *client.Client, by string) string {
	s.t.Helper()
	var got reports.Report
	query := url.Values{"by": {by}, "from": {"2026-01-14"}, "to": {"2026-01-14"}}
	if code := s.call(calls, "runsReport", client.Input{Query: query}, &got); code != "" {
		return code
	}
	said := []string{}
	for _, row := range got.Rows {
		said = append(said, fmt.Sprintf("%s: %s %d", row.Task, row.Value, row.Runs))
	}
	return fmt.Sprintf("%s; other %d; withheld %v", strings.Join(said, ", "), got.Other, got.Withheld)
}

// asks records a question of each person from the first to the last one, with the end that it had.
func (s *stage) asks(first, last int, ending string) {
	s.t.Helper()
	for number := first; number <= last; number++ {
		assistant := s.client("k05", colleague(number))
		_, _, code := s.records(assistant, fmt.Sprintf("%s %d", ending, number), map[string]any{
			"task": "answer", "parts": []map[string]any{
				{"origin": "agent_action", "kind": "outcome", "code": ending},
			},
		})
		if code != "" {
			s.t.Fatal(code)
		}
	}
}

func TestAReportShowsNoPerson(t *testing.T) {
	s := start(t)
	admin := s.client("k01", anna)
	if got := s.reported(admin, reports.Outcome); got != "; other 0; withheld false" {
		t.Errorf("without runs: %s", got)
	}
	s.asks(1, 4, "answered")
	if got := s.reported(admin, reports.Outcome); got != "; other 0; withheld true" {
		t.Errorf("four people: %s", got)
	}
	s.asks(5, 6, "answered")
	s.asks(1, 2, "abstained.no_source")
	if got := s.reported(admin, reports.Outcome); got != "; other 8; withheld false" {
		t.Errorf("two people without an answer: %s", got)
	}
	s.asks(3, 5, "abstained.no_source")
	wanted := "answer: abstained.no_source 5, answer: answered 6; other 0; withheld false"
	if got := s.reported(admin, reports.Outcome); got != wanted {
		t.Errorf("five people without an answer: %s", got)
	}
}

func TestAReportCountsSourcesAndFeedback(t *testing.T) {
	s := start(t)
	for number := range 5 {
		assistant := s.client("k05", colleague(number))
		run, _, code := s.records(assistant, string(colleague(number)), answered())
		if code == "" {
			_, code = s.rates(assistant, run, "one", map[string]any{"class": "helpful"})
		}
		if code != "" {
			t.Fatal(code)
		}
	}
	for by, wanted := range map[string]string{
		reports.Source:   "answer: graph 5; other 0; withheld false",
		reports.Feedback: "answer: helpful 5; other 0; withheld false",
	} {
		if got := s.reported(s.client("k01", anna), by); got != wanted {
			t.Errorf("by %s: %s", by, got)
		}
	}
}

func TestWhoSeesAReport(t *testing.T) {
	s := start(t)
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == ben && asked.Action == "knowledge.manage" &&
			asked.Resource.Type == "KnowledgeScope" && asked.Resource.ID == "area/sales"
	})
	if got := s.reported(s.client("k01", ben), reports.Source); got != "; other 0; withheld false" {
		t.Errorf("who sets up the knowledge: %s", got)
	}
	if got := s.reported(s.client("k01", anna), reports.Source); got != "forbidden.denied" {
		t.Errorf("anybody else: %s", got)
	}
	s.Rules.Fail("halted.provider")
	if got := s.reported(s.client("k01", ben), reports.Source); got != "halted.provider" {
		t.Errorf("without K03: %s", got)
	}
	query := url.Values{"by": {reports.Source}, "from": {"2026-01-14"}, "to": {"2026-01-13"}}
	code := s.call(s.client("k01", ben), "runsReport", client.Input{Query: query}, nil)
	if code != "invalid.request" {
		t.Errorf("a period that ends before it begins: %q", code)
	}
}
