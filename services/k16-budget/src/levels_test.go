// Test of what K15 gets to know about budgets (K16 LLD 3.5).

package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// areaLevel finds the level of the monthly budget of the area default in a report.
var areaLevel = regexp.MustCompile(`\{"stringValue":"default"\}\},` +
	`\{"key":"kind","value":\{"stringValue":"hard-month"\}\}\],"timeUnixNano":"[0-9]+","asDouble":([0-9.]+)`)

// K15 sees how much of the budget of an area is used, until the budget is gone. No group and no person
// is in anything the unit reports.
func TestWhatK15SeesOfABudget(t *testing.T) {
	s := start(t)
	area := s.budget("area", "default", 10)
	s.budget("group", "g-field", 10)
	s.budget("user", string(anna), 10)
	gateway := s.client("k10", of(anna))
	made := s.reserves(gateway, wants(9.5))
	if code := s.call(gateway, "commit", about(made.ID, map[string]any{"amount_cents": 9.5}), nil); code != "" {
		t.Fatal(code)
	}
	shows := func(level string) func() bool {
		return func() bool {
			found := areaLevel.FindAllStringSubmatch(s.Collector.Reported("k16"), -1)
			return len(found) > 0 && found[len(found)-1][1] == level
		}
	}
	s.wait("nine and a half of ten cents", shows("0.95"))
	gone := client.Input{Path: map[string]string{"budget": string(area)}}
	if code := s.call(s.administrator(), "deleteBudget", gone, nil); code != "" {
		t.Fatal(code)
	}
	s.wait("nothing is used of a budget that is gone", shows("0"))
	said := s.Collector.Reported("k16")
	for _, name := range []string{string(anna), "g-field"} {
		if strings.Contains(said, name) {
			t.Errorf("K15 gets to know %s", name)
		}
	}
}
