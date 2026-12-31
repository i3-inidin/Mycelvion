// Package measurements asks the stores of K15 what the units have reported: k15-metrics for measurements,
// k15-logs and k15-traces for lines and steps that have lost something.
package measurements

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

// remembered is how long before a window the store looks for the last report of a unit. After a longer
// silence everything a unit has counted since its start would seem to be new.
const remembered = 6 * time.Hour

// The measurements of all units (contract k15.telemetry.v1) by the names they have in the store.
const (
	requests = `{__name__=~"mycelvion_k.._requests_duration_seconds_count",code!="ok"}`
	refusals = `{__name__=~"mycelvion_k.._refusals_total"}`
	ready    = `{__name__=~"mycelvion_k.._ready"}`
)

// Store is the program k15-metrics behind its companion.
type Store struct{ program }

// New returns the store at an address. The transport proves who asks.
func New(address string, transport http.RoundTripper) *Store {
	return &Store{reach("k15-metrics", address, transport)}
}

// Errors implements deviations.Source. For a component they are the errors with which it has answered, for
// the other dimensions what agents did not get.
func (s *Store) Errors(
	ctx context.Context, until time.Time, length time.Duration,
) ([]deviations.Tally, error) {
	var found []deviations.Tally
	add := func(each sample, dimension deviations.Dimension, label string) {
		// An agent, a tool or a type of actions is empty where the unit does not know it.
		if name := each.labels[label]; name != "" {
			found = append(found, deviations.Tally{
				Dimension: dimension, Name: name, Code: each.labels["code"], Events: each.number,
			})
		}
	}
	answers, err := s.ask(ctx, until, fresh(requests, "service_name, code", length))
	if err != nil {
		return nil, err
	}
	for _, each := range answers {
		add(each, deviations.Component, "service_name")
	}
	if answers, err = s.ask(ctx, until, fresh(refusals, "agent, tool, action_type, code", length)); err != nil {
		return nil, err
	}
	for _, each := range answers {
		for _, dimension := range []deviations.Dimension{deviations.Agent, deviations.Tool, deviations.ActionType} {
			add(each, dimension, string(dimension))
		}
	}
	return found, nil
}

// Heard implements deviations.Source.
func (s *Store) Heard(ctx context.Context, until time.Time, length time.Duration) (bool, error) {
	answers, err := s.ask(ctx, until, fmt.Sprintf("count(last_over_time(%s[%s]))", ready, seconds(length)))
	return len(answers) > 0, err
}

// fresh returns the question by how much counters have grown in a length of time. A counter begins anew with
// every start of a unit, and then it has other labels: one that was not there before has grown from zero.
func fresh(counters, by string, length time.Duration) string {
	window := seconds(length)
	last := fmt.Sprintf("last_over_time(%s[%s])", counters, window)
	return fmt.Sprintf("sum by (%s) (%s - (last_over_time(%s[%s] offset %s) or %s * 0)) > 0",
		by, last, counters, seconds(remembered), window, last)
}

// seconds writes a length of time as the store reads it.
func seconds(length time.Duration) string {
	return strconv.Itoa(int(length.Seconds())) + "s"
}

// ask puts a question about a moment to the store.
func (s *Store) ask(ctx context.Context, at time.Time, question string) ([]sample, error) {
	return s.count(ctx, "/api/v1/query", at, question)
}
