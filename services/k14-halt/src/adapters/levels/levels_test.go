package levels_test

import (
	"context"
	"maps"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/levels"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

// scopes is of how many scopes there can be halts, and waits of how many kinds a second person is needed.
var scopes, waits = len(halts.Orderable) + 1, 2

// level finds the kinds and the numbers of a measurement in a report.
var level = regexp.MustCompile(`"kind","value":\{"stringValue":"([a-z_]+)"\}\}\],` +
	`"timeUnixNano":"[0-9]+","asDouble":([0-9.]+)`)

// station is a node that reports to K15.
type station struct {
	*testing.T
	node     *haltstest.Node
	reporter *telemetry.Reporter
}

// newStation returns a node without halts.
func newStation(t *testing.T) *station {
	t.Helper()
	s := &station{t, haltstest.New(), telemetry.New(telemetry.Source{Installation: "test", Workload: "k14"})}
	levels.Report(s.reporter, func(read func(book *halts.Book)) error { return s.node.Read(s.Context(), read) })
	return s
}

// expect lets the node report and checks of how many kinds it has a level, and those that are not zero.
func (s *station) expect(measurement string, kinds int, want map[string]string) {
	s.Helper()
	report := ""
	ended, end := context.WithCancel(s.Context())
	end()
	s.reporter.Run(ended, time.Hour, func(_ context.Context, path string, message []byte) error {
		if path == "/v1/metrics" {
			report += string(message)
		}
		return nil
	})
	found := map[string]string{}
	_, after, _ := strings.Cut(report, `"mycelvion.k14.`+measurement+`"`)
	points, _, _ := strings.Cut(after, `"name"`)
	reported := level.FindAllStringSubmatch(points, -1)
	for _, each := range reported {
		if each[2] != "0" {
			found[each[1]] = each[2]
		}
	}
	if len(reported) != kinds || !maps.Equal(found, want) {
		s.Errorf("%s: %v of %d kinds, expected %v; the report is %s", measurement, found, len(reported), want, report)
	}
}

// K15 gets the number and the age for every scope, also while a halt is only observed, and nothing at all
// from a node without a majority.
func TestReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newStation(t)
		s.expect("halts.in-force", scopes, nil)
		first := s.node.Order(t, halts.Tool, "mail-gateway")
		time.Sleep(time.Minute)
		s.node.Order(t, halts.Tool, "crm-gateway")
		s.node.Order(t, halts.Agent, "a-01h2xcejqtf2nbrexx3vqjhp41")
		time.Sleep(time.Second)
		s.node.Release(t, first.ID, 15)
		s.expect("halts.in-force", scopes, map[string]string{"tool": "2", "agent": "1"})
		s.expect("halts.age", scopes, map[string]string{"tool": "61", "agent": "1"})
		s.node.Isolate(true)
		s.expect("halts.in-force", 0, nil)
		s.expect("halts.age", 0, nil)
		s.node.Isolate(false)
		time.Sleep(15 * time.Minute)
		s.node.Order(t, halts.Key, "k14.release/first@1") // the next command ends the observation
		s.expect("halts.in-force", scopes, map[string]string{"tool": "1", "agent": "1", "key": "1"})
		s.expect("halts.age", scopes, map[string]string{"tool": "901", "agent": "901"})
	})
}

// K15 learns that somebody wants to halt the installation or to go on, and that a second person has to
// agree. Without a majority the node does not know.
func TestSecondPerson(t *testing.T) {
	s := newStation(t)
	s.expect("confirmations.waiting", waits, nil)
	halt := s.node.Order(t, halts.Installation, "")
	s.expect("confirmations.waiting", waits, map[string]string{"halt": "1"})
	s.expect("halts.in-force", scopes, nil)
	s.node.Confirm(t, halt.ID)
	s.expect("confirmations.waiting", waits, nil)
	s.node.Release(t, halt.ID, 15)
	s.expect("confirmations.waiting", waits, map[string]string{"release": "1"})
	s.node.Isolate(true)
	s.expect("confirmations.waiting", 0, nil)
}
