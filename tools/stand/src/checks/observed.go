// Telemetry: K15 hears from every unit, whatever else is missing, and keeps nothing that has no place
// there (K15 LLD 2 and 6).

package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// firstReports bounds how long it may take until every unit has reported and every rule of the alerts
	// has been worked out. Those that look back for days have their turn once a minute.
	firstReports = 90 * time.Second
	// smuggled marks what a report brings along although it must not.
	smuggled = "smuggled"
	// brokenRun and brokenTrace are the run and the trace that the broken unit reports about.
	brokenRun   = "run-kept"
	brokenTrace = "5b8efff798038103d269b633813fc60c"
)

// mute are the units that cannot report yet: the library of the units in Rust sends no telemetry.
var mute = []string{"k18"}

// broken holds one report of each kind from a unit that filters nothing: it has names that are not on
// the list, a person, a text where a name belongs, and it pretends to be another unit.
var broken = map[string]string{
	"metrics": `{"resourceMetrics": [{"resource": ` + sender + `, "scopeMetrics": [{"scope": ` + scope + `,
		"metrics": [{"name": "mycelvion.stand.check", "gauge": {"dataPoints": [{"asInt": "1",
			"timeUnixNano": "NOW", "attributes": [
				{"key": "operation", "value": {"stringValue": "a smuggled text"}},
				{"key": "run", "value": {"stringValue": "smuggled"}},
				{"key": "kind", "value": {"stringValue": "metrics-kept"}}, ` + forbidden + `]}]}}]}]}]}`,
	"traces": `{"resourceSpans": [{"resource": ` + sender + `, "scopeSpans": [{"scope": ` + scope + `,
		"spans": [{"traceId": "` + brokenTrace + `", "spanId": "eee19b7ec3c1b174",
			"name": "check", "kind": 2, "startTimeUnixNano": "NOW", "endTimeUnixNano": "NOW", "attributes": [
				{"key": "operation", "value": {"stringValue": "a smuggled text"}},
				{"key": "run", "value": {"stringValue": "` + brokenRun + `"}}, ` + forbidden + `],
			"events": [{"name": "check", "timeUnixNano": "NOW", "attributes": [
				{"key": "question", "value": {"stringValue": "smuggled"}}]}]}]}]}]}`,
	"logs": `{"resourceLogs": [{"resource": ` + sender + `, "scopeLogs": [{"scope": ` + scope + `,
		"logRecords": [{"timeUnixNano": "NOW", "body": {"stringValue": "check for smuggled@example.org"},
			"attributes": [
				{"key": "run", "value": {"stringValue": "` + brokenRun + `"}},
				{"key": "error", "value": {"stringValue": "refused p-smuggled000000000000000001"}},
				` + forbidden + `]}]}]}]}`,
}

const (
	sender = `{"attributes": [{"key": "service.name", "value": {"stringValue": "smuggled"}},
		{"key": "host.name", "value": {"stringValue": "smuggled"}}]}`
	scope     = `{"attributes": [{"key": "question", "value": {"stringValue": "smuggled"}}]}`
	forbidden = `{"key": "question", "value": {"stringValue": "smuggled"}},
		{"key": "agent", "value": {"stringValue": "p-smuggled000000000000000001"}}`
)

// arrived says what K15 has of each broken report, as its store writes it: what is allowed, and the mark
// of the collector for everything it has taken away.
var arrived = map[string][]string{
	"metrics": {"metrics-kept", `"dropped":"4"`},
	"traces":  {brokenRun, `"dropped","value":{"intValue":"4"}`},
	"logs":    {brokenRun, `"dropped":"3"`},
}

// alarming names the alerts that must arrive now: the one that is always there, one because the broken
// reports bring something that K15 does not take, and one because without a trust kernel all units answer
// with errors that need somebody at once.
var alarming = []string{"AlertsWork", "TelemetryDropped", "SeriousError"}

// observed checks what K15 has after a while: reports of every unit, the alerts that follow from them, and
// nothing of what a broken unit has smuggled in. Then the dashboards have to show it.
func observed(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	for kind, report := range broken {
		report = strings.ReplaceAll(report, "NOW", strconv.FormatInt(time.Now().UnixNano(), 10))
		if err := deliver(ctx, stand, units.Users(collector)[0], kind, report); err != nil {
			return err
		}
	}
	for end := time.Now().Add(firstReports); ; {
		alerts, err := alerted(ctx, stand)
		for _, name := range alarming {
			if !slices.Contains(alerts, name) {
				err = errors.Join(err, fmt.Errorf("the alert %s does not arrive", name))
			}
		}
		err = errors.Join(err, working(ctx, stand), look(ctx, stand, units))
		var empty []string
		if err == nil {
			empty, err = shown(ctx, stand, units)
		}
		if err == nil || time.Now().After(end) {
			fmt.Printf("telemetry of %d units, without %v, which cannot report yet; alerts: %v, "+
				"panels with nothing to show: %q, faults: %v\n",
				len(units.Units)-len(mute), mute, alerts, empty, err)
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// look says which units have not reported yet, what of the broken reports has not arrived, and what has
// arrived although it must not.
func look(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	series, senders, err := measured(ctx, stand)
	if err != nil {
		return err
	}
	lines, err := logged(ctx, stand)
	if err != nil {
		return err
	}
	steps, err := traced(ctx, stand)
	if err != nil {
		return err
	}
	var faults []error
	for _, unit := range units.Units {
		if !slices.Contains(senders, unit.Workload) && !slices.Contains(mute, unit.Workload) {
			faults = append(faults, fmt.Errorf("%s does not report to K15", unit.Name))
		}
	}
	for kind, kept := range map[string]string{"metrics": series, "traces": steps, "logs": lines} {
		for _, part := range arrived[kind] {
			if !strings.Contains(kept, part) {
				faults = append(faults, fmt.Errorf("K15 does not have %s in its %s", part, kind))
			}
		}
		if strings.Contains(kept, smuggled) {
			faults = append(faults, fmt.Errorf("K15 has something in its %s that it must not have", kind))
		}
	}
	return errors.Join(faults...)
}
