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
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/levels"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

// level finds the scopes and the numbers of a measurement in a report.
var level = regexp.MustCompile(`"kind","value":\{"stringValue":"([a-z_]+)"\}\}\],` +
	`"timeUnixNano":"[0-9]+","asDouble":([0-9.]+)`)

// station is a node that reports to K15.
type station struct {
	*testing.T
	node     *haltstest.Node
	reporter *telemetry.Reporter
}

// state returns the halts in force as the real node does.
func (s *station) state() (halts.State, error) {
	var state halts.State
	err := s.node.Read(s.Context(), func(book *halts.Book) { state = book.State(wire.Now()) })
	return state, err
}

// expect lets the node report and checks the levels that are not zero. A report has all scopes or, if
// nothing is wanted, none.
func (s *station) expect(measurement string, want map[string]string) {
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
	found, count := map[string]string{}, 0
	if want != nil {
		count = len(halts.Orderable) + 1
	}
	_, after, _ := strings.Cut(report, `"mycelvion.k14.`+measurement+`"`)
	points, _, _ := strings.Cut(after, `"name"`)
	scopes := level.FindAllStringSubmatch(points, -1)
	for _, each := range scopes {
		if each[2] != "0" {
			found[each[1]] = each[2]
		}
	}
	if len(scopes) != count || !maps.Equal(found, want) {
		s.Errorf("%s: %v of %d scopes, expected %v; the report is %s", measurement, found, len(scopes), want, report)
	}
}

// K15 gets the number and the age for every scope, also while a halt is only observed, and nothing at all
// from a node without a majority.
func TestReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &station{t, haltstest.New(), telemetry.New(telemetry.Source{Installation: "test", Workload: "k14"})}
		levels.Report(s.reporter, s.state)
		s.expect("halts.in-force", map[string]string{})
		first := s.node.Order(t, halts.Tool, "mail/send")
		time.Sleep(time.Minute)
		s.node.Order(t, halts.Tool, "crm/update")
		s.node.Order(t, halts.Agent, "a-01h2xcejqtf2nbrexx3vqjhp41")
		time.Sleep(time.Second)
		s.node.Release(t, first.ID, 15)
		s.expect("halts.in-force", map[string]string{"tool": "2", "agent": "1"})
		s.expect("halts.age", map[string]string{"tool": "61", "agent": "1"})
		s.node.Isolate(true)
		s.expect("halts.in-force", nil)
		s.expect("halts.age", nil)
		s.node.Isolate(false)
		time.Sleep(15 * time.Minute)
		s.node.Order(t, halts.Key, "k14.release/first@1") // the next command ends the observation
		s.expect("halts.in-force", map[string]string{"tool": "1", "agent": "1", "key": "1"})
		s.expect("halts.age", map[string]string{"tool": "901", "agent": "901"})
	})
}
