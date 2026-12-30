// Package deviations finds out what is refused or fails far more often than usual (K15 LLD 5). Agents,
// tools, types of actions and components are compared with themselves. There is nothing about people here.
package deviations

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// Dimension is the kind of a thing that is compared.
type Dimension string

// The dimensions of k15.events.v1.
const (
	Agent      Dimension = "agent"
	Tool       Dimension = "tool"
	ActionType Dimension = "action_type"
	Component  Dimension = "component"
)

// Dimensions are all of them.
var Dimensions = []Dimension{Agent, Tool, ActionType, Component}

// Metric is what is counted.
type Metric string

const (
	// Refused counts what somebody had no right to.
	Refused Metric = "refused"
	// Failed counts what a component, or something behind it, could not do.
	Failed Metric = "failed"
)

// Metrics are all of them.
var Metrics = []Metric{Refused, Failed}

// Subject is what a finding is about.
type Subject struct {
	Dimension Dimension
	// Name is the pseudonym of an agent, or the name of a tool, a type of actions or a component.
	Name   string
	Metric Metric
}

// Tally says how often an error code came up with one thing.
type Tally struct {
	Dimension Dimension
	Name      string
	Code      string
	Events    float64
}

// metricOf says as what an error code counts, and whether it counts at all. A mistake in a request and a
// conflict do not; neither do a full queue and what is not built yet, as in the error budget (3). A halt
// does not either. People have ordered it, or K14 knows its reason, and while a halt that K14 has released
// is under observation, a finding brings it back (K14 LLD 3.4): its own refusals must not do that.
func metricOf(code string) (Metric, bool) {
	_, rest, _ := strings.Cut(code, ".")
	class, reason, _ := strings.Cut(rest, ".")
	switch problem.Class(class) {
	case problem.Forbidden:
		return Refused, true
	case problem.Internal:
		return Failed, true
	case problem.Unavailable:
		return Failed, reason != "not_built" && reason != "overloaded"
	}
	return "", false
}

// total is how often something has happened to one subject, and with which error codes.
type total struct {
	events float64
	codes  map[string]float64
}

// sorted adds up what counts, by subject.
func sorted(tallies []Tally) map[Subject]*total {
	totals := map[Subject]*total{}
	for _, each := range tallies {
		metric, counts := metricOf(each.Code)
		if !counts {
			continue
		}
		subject := Subject{each.Dimension, each.Name, metric}
		if totals[subject] == nil {
			totals[subject] = &total{codes: map[string]float64{}}
		}
		totals[subject].events += each.Events
		totals[subject].codes[each.Code] += each.Events
	}
	return totals
}

// mostly returns the error code that came most often.
func (t *total) mostly() string {
	most := ""
	for _, code := range slices.Sorted(maps.Keys(t.codes)) {
		if t.codes[code] > t.codes[most] {
			most = code
		}
	}
	return most
}

// deviation returns the average of what is usual, and by how many standard deviations a number is above
// it. Rare things vary by chance alone, so the standard deviation counts as at least the root of the
// average and as at least one event. There are at least two usual numbers.
func deviation(number float64, usual []float64) (average, deviations float64) {
	size := float64(len(usual))
	sum, squares := 0.0, 0.0
	for _, each := range usual {
		sum += each
	}
	average = sum / size
	for _, each := range usual {
		squares += (each - average) * (each - average)
	}
	spread := max(math.Sqrt(squares/(size-1)), math.Sqrt(average), 1)
	return average, (number - average) / spread
}
