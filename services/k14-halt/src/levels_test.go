package main

import (
	"regexp"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// What the reports of the unit have about halts of tools, and about events that wait for the transport.
var (
	oneTool = regexp.MustCompile(`"mycelvion\.k14\.halts\.in-force".*?"stringValue":"tool"\}\}\],` +
		`"timeUnixNano":"[0-9]+","asDouble":1[,}]`)
	late = regexp.MustCompile(`"mycelvion\.k14\.outbox\.age".*?"stringValue":"announcements"\}\}\],` +
		`"timeUnixNano":"[0-9]+","asDouble":[1-9]`)
)

// K15 sees that a tool is halted, and that the event about it does not get to anybody, because this unit
// has no transport.
func TestReportsToK15(t *testing.T) {
	i := newInstallation(t, nil)
	i.expect(anna, "orderHalt", "", wish(halts.Tool, "mail-gateway"), "active")
	i.eventually("a report about the halt and the event", func() (bool, any) {
		said := i.kernel.Collector.Reported("k14")
		return oneTool.MatchString(said) && late.MatchString(said), said[max(0, len(said)-5000):]
	})
}
