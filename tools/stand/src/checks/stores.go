// The programs of K15 as their users see them: the collector takes reports, the stores answer.

package checks

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

const (
	// collector is the program that takes the telemetry of all units. It uses every store.
	collector = "k15-collector"
	// metricStore keeps the measurements, logStore the log lines, traceStore the steps of runs.
	metricStore = "k15-metrics"
	logStore    = "k15-logs"
	traceStore  = "k15-traces"
	// alertStore passes on the alerts that the store for measurements raises.
	alertStore = "k15-alerts"
	// maxAnswer bounds what a store may answer.
	maxAnswer = 64 << 20
)

// deliver sends one report to the collector as a unit.
func deliver(ctx context.Context, stand *containers.Stand, unit, kind, report string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, stand.Address(collector)+"/v1/"+kind,
		strings.NewReader(report))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	if _, err = exchange(stand, unit, collector, request); err != nil {
		return fmt.Errorf("send %s to K15: %w", kind, err)
	}
	return nil
}

// measured returns all series of the store for measurements as a text, and who has sent them.
func measured(ctx context.Context, stand *containers.Stand) (string, []string, error) {
	every := url.Values{"match[]": {`{__name__=~".+"}`}}
	text, err := ask(ctx, stand, collector, metricStore, "/api/v1/series?"+every.Encode())
	if err != nil {
		return "", nil, err
	}
	var answer struct {
		Series []map[string]string `json:"data"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return "", nil, fmt.Errorf("read the answer of %s: %w", metricStore, err)
	}
	var senders []string
	for _, each := range answer.Series {
		senders = append(senders, each["service_name"])
	}
	return text, senders, nil
}

// working returns an error for every rule that the store for measurements cannot work out, because its
// alert would never fire.
func working(ctx context.Context, stand *containers.Stand) error {
	text, err := ask(ctx, stand, collector, metricStore, "/api/v1/rules")
	if err != nil {
		return err
	}
	var answer struct {
		Data struct {
			Groups []struct {
				Rules []struct {
					Name   string `json:"name"`
					Health string `json:"health"`
					Error  string `json:"lastError"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return fmt.Errorf("read the rules of %s: %w", metricStore, err)
	}
	var faults []error
	for _, group := range answer.Data.Groups {
		for _, rule := range group.Rules {
			if rule.Health != "ok" {
				faults = append(faults, fmt.Errorf("the rule %s is %s: %s", rule.Name, rule.Health, rule.Error))
			}
		}
	}
	return errors.Join(faults...)
}

// marked returns an error when K15 does not say that the collector has taken something from the step and the
// line of the broken report.
func marked(ctx context.Context, stand *containers.Stand) error {
	var faults []error
	for _, kind := range []string{"step", "line"} {
		question := url.Values{"query": {`mycelvion_k15_telemetry_dropped{kind="` + kind + `"} > 0`}}
		found, err := ask(ctx, stand, collector, metricStore, "/api/v1/query?"+question.Encode())
		if err == nil && !strings.Contains(found, `"caller"`) {
			err = fmt.Errorf("K15 does not count what the collector has taken from a %s", kind)
		}
		faults = append(faults, err)
	}
	return errors.Join(faults...)
}

// alerted returns the names of the alerts that have arrived where they are passed on.
func alerted(ctx context.Context, stand *containers.Stand) ([]string, error) {
	text, err := ask(ctx, stand, metricStore, alertStore, "/api/v2/alerts")
	if err != nil {
		return nil, err
	}
	var alerts []struct {
		Labels map[string]string `json:"labels"`
	}
	if err := json.Unmarshal([]byte(text), &alerts); err != nil {
		return nil, fmt.Errorf("read the alerts of %s: %w", alertStore, err)
	}
	var names []string
	for _, each := range alerts {
		names = append(names, each.Labels["alertname"])
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// logged returns the names of all who have sent lines to the store for them, and the line of the broken
// report with everything it has with it.
func logged(ctx context.Context, stand *containers.Stand) (string, error) {
	senders, err := ask(ctx, stand, collector, logStore, "/loki/api/v1/label/service_name/values")
	if err != nil {
		return "", err
	}
	line := url.Values{"query": {`{service_name=~".+"} | run="` + brokenRun + `"`}}
	found, err := ask(ctx, stand, collector, logStore, "/loki/api/v1/query_range?"+line.Encode())
	return senders + found, err
}

// traced returns the names of all who have sent steps to the store for them, and the steps of the broken
// report with everything they have with them.
func traced(ctx context.Context, stand *containers.Stand) (string, error) {
	senders, err := ask(ctx, stand, collector, traceStore, "/api/v2/search/tag/resource.service.name/values")
	if err != nil {
		return "", err
	}
	found, err := ask(ctx, stand, collector, traceStore, "/api/v2/traces/"+brokenTrace)
	return senders + found, err
}

// ask puts a question to a program as one of its users and returns the text of the answer.
func ask(ctx context.Context, stand *containers.Stand, user, program, question string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, stand.Address(program)+question, nil)
	if err != nil {
		return "", err
	}
	content, err := exchange(stand, user, program, request)
	return string(content), err
}

// exchange sends a request to a program as one of its users and returns the answer.
func exchange(stand *containers.Stand, user, program string, request *http.Request) ([]byte, error) {
	own, err := stand.Identity(request.Context(), user)
	if err != nil {
		return nil, err
	}
	transport := own.Transport(program)
	defer transport.CloseIdleConnections()
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, fmt.Errorf("%s does not answer: %w", program, err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err == nil && response.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s answers with status %d: %s", program, response.StatusCode, content)
	}
	return content, err
}
