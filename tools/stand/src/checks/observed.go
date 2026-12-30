// Telemetry: K15 hears from every unit, whatever else is missing, and keeps nothing that has no place
// there (K15 LLD 2 and 6).

package checks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// collector is the program that takes the telemetry of all units. It writes what it keeps into its
	// log.
	collector = "k15-collector"
	// firstReports bounds how long it may take until every unit has reported.
	firstReports = 30 * time.Second
	// smuggled marks what a report brings along although it must not.
	smuggled = "smuggled"
)

// mute are the units that cannot report yet: the library of the units in Rust sends no telemetry.
var mute = []string{"k18"}

// senders finds the names of those who have reported.
var senders = regexp.MustCompile(`service\.name=(\S*)`)

// broken holds one report of each kind from a unit that filters nothing: it has a name that is not on
// the list, a person, a text where a name belongs, and it pretends to be another unit. Only the names
// that end in "-kept" may arrive.
var broken = map[string]string{
	"metrics": `{"resourceMetrics": [{"resource": ` + sender + `, "scopeMetrics": [{"scope": ` + scope + `,
		"metrics": [{"name": "mycelvion.stand.check", "gauge": {"dataPoints": [{"asInt": "1", "attributes": [
			{"key": "operation", "value": {"stringValue": "a smuggled text"}},
			{"key": "run", "value": {"stringValue": "metrics-kept"}}, ` + forbidden + `]}]}}]}]}]}`,
	"traces": `{"resourceSpans": [{"resource": ` + sender + `, "scopeSpans": [{"scope": ` + scope + `,
		"spans": [{"traceId": "5b8efff798038103d269b633813fc60c", "spanId": "eee19b7ec3c1b174",
			"name": "check", "kind": 2, "attributes": [
				{"key": "operation", "value": {"stringValue": "a smuggled text"}},
				{"key": "run", "value": {"stringValue": "traces-kept"}}, ` + forbidden + `],
			"events": [{"name": "check", "attributes": [
				{"key": "question", "value": {"stringValue": "smuggled"}}]}]}]}]}]}`,
	"logs": `{"resourceLogs": [{"resource": ` + sender + `, "scopeLogs": [{"scope": ` + scope + `,
		"logRecords": [{"body": {"stringValue": "check for smuggled@example.org"}, "attributes": [
			{"key": "run", "value": {"stringValue": "logs-kept"}},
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

// observed checks what K15 has after a while: reports of every unit, and nothing of what a broken unit
// has smuggled in.
func observed(ctx context.Context, stand *containers.Stand, units *installation.Installation) error {
	for kind, report := range broken {
		if err := deliver(ctx, stand, units.Users(collector)[0], kind, report); err != nil {
			return err
		}
	}
	for end := time.Now().Add(firstReports); ; {
		said, err := stand.Said(ctx, collector)
		if err != nil {
			return err
		}
		if err = missing(said, units); err == nil || time.Now().After(end) {
			if strings.Contains(said, smuggled) {
				err = errors.Join(err, errors.New("K15 has something that it must not have"))
			}
			fmt.Printf("telemetry of %d units, without %v, which cannot report yet; faults: %v\n",
				len(units.Units)-len(mute), mute, err)
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// missing says which units have not reported yet, and what of the broken reports has not arrived.
func missing(said string, units *installation.Installation) error {
	var names []string
	for _, found := range senders.FindAllStringSubmatch(said, -1) {
		names = append(names, found[1])
	}
	var faults []error
	for _, unit := range units.Units {
		if !slices.Contains(names, unit.Workload) && !slices.Contains(mute, unit.Workload) {
			faults = append(faults, fmt.Errorf("%s does not report to K15", unit.Name))
		}
	}
	for kind := range broken {
		if !strings.Contains(said, "run="+kind+"-kept") {
			faults = append(faults, fmt.Errorf("K15 has not kept what is allowed in %s", kind))
		}
	}
	return errors.Join(faults...)
}

// deliver sends one report to the collector as a unit.
func deliver(ctx context.Context, stand *containers.Stand, unit, kind, report string) error {
	own, err := stand.Identity(ctx, unit)
	if err != nil {
		return err
	}
	transport := own.Transport(collector)
	defer transport.CloseIdleConnections()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, stand.Address(collector)+"/v1/"+kind,
		strings.NewReader(report))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := transport.RoundTrip(request)
	if err != nil {
		return fmt.Errorf("send %s to K15: %w", kind, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("K15 answers %s with status %d: %s", kind, response.StatusCode, text)
	}
	return nil
}
