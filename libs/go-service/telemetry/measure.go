// Measurements: counters, levels and times, each with the attributes it was made with.

package telemetry

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// maxSeries bounds the combinations of values that one measurement keeps.
const maxSeries = 2000

// form is the kind of a measurement, in the words of the contract.
type form string

const (
	counter form = "counter"
	level   form = "level"
	timer   form = "timer"
)

// bounds are the limits of the ranges into which times are sorted, in seconds. Among them are the targets
// for which K15 has an alert (K15 LLD 3), and those of a decision (K03 LLD 8) and of a token (K02 LLD 7.1): only
// at a limit can it tell whether a time is above the target. Each one more is a series more in K15 for every
// combination of values.
var bounds = []float64{
	0.005, 0.01, 0.015, 0.02, 0.025, 0.03, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 3, 5, 6, 10, 15, 30, 60,
}

// instrument is one measurement with a series for every combination of values.
type instrument struct {
	description

	reporter *Reporter
	// valid says that its attributes are in the contract, and that it is what the contract says about it.
	valid bool
	// series is guarded by the lock of the reporter.
	series map[string]*series
}

// series holds the measured numbers of one combination of values.
type series struct {
	values []string
	// total counts events, or the entries of all ranges of a timer.
	total  int64
	number float64
	ranges []int64
}

// Counter counts things that happened, e.g. executed actions.
type Counter struct{ of *instrument }

// Counter returns the counter mycelvion.<kNN>.<name>. The unit names what is counted, e.g. {action}.
func (r *Reporter) Counter(name, unit string, attributes ...Name) Counter {
	return Counter{r.instrument(name, unit, counter, attributes)}
}

// Add counts n things. There is one value for each attribute of the counter, in the same order.
func (c Counter) Add(n int, values ...string) {
	c.of.record(values, func(found *series) { found.total += int64(n) })
}

// Gauge holds how much there is of something, e.g. waiting messages.
type Gauge struct{ of *instrument }

// Gauge returns the level mycelvion.<kNN>.<name>.
func (r *Reporter) Gauge(name, unit string, attributes ...Name) Gauge {
	return Gauge{r.instrument(name, unit, level, attributes)}
}

// Set replaces the level for the given values.
func (g Gauge) Set(amount float64, values ...string) {
	g.of.record(values, func(found *series) { found.number = amount })
}

// Forget removes the level for every value. Nobody knows it now, so the reports say nothing about it until
// it is set again, instead of repeating an old one.
func (g Gauge) Forget() {
	if g.of == nil {
		return
	}
	g.of.reporter.mu.Lock()
	defer g.of.reporter.mu.Unlock()
	clear(g.of.series)
}

// Timer measures how long something takes.
type Timer struct{ of *instrument }

// Timer returns the timer mycelvion.<kNN>.<name>; its unit is seconds.
func (r *Reporter) Timer(name string, attributes ...Name) Timer {
	return Timer{r.instrument(name, "s", timer, attributes)}
}

// Record adds one duration.
func (t Timer) Record(duration time.Duration, values ...string) {
	t.of.record(values, func(found *series) {
		if found.ranges == nil {
			found.ranges = make([]int64, len(bounds)+1)
		}
		place, _ := slices.BinarySearch(bounds, duration.Seconds())
		found.ranges[place]++
		found.total++
		found.number += duration.Seconds()
	})
}

// Before registers a function that runs before every report, to set levels that nobody reports by
// himself.
func (r *Reporter) Before(set func()) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.before = append(r.before, set)
}

// instrument returns the measurement with a name and makes it at its first use. Two uses of one name
// that do not fit together, or one that does not fit the contract, are a mistake in the code; what they
// measure is counted as lost.
func (r *Reporter) instrument(name, unit string, kind form, attributes []Name) *instrument {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.instruments[name]
	if known == nil {
		made := description{Name: name, Form: kind, Unit: unit, Attributes: attributes}
		known = &instrument{description: made, reporter: r, series: map[string]*series{}}
		known.valid = inMeasurements(attributes) && declared.agreed(r.component, made)
		r.instruments[name] = known
	}
	fits := known.Form == kind && known.Unit == unit && slices.Equal(known.Attributes, attributes)
	if !fits || !known.valid {
		r.lose("measurement", 1)
		return nil
	}
	return known
}

// record changes the series of the given values.
func (i *instrument) record(values []string, change func(*series)) {
	if i == nil {
		return
	}
	i.reporter.mu.Lock()
	defer i.reporter.mu.Unlock()
	key := strings.Join(values, "\x00")
	found := i.series[key]
	if found == nil {
		if len(values) != len(i.Attributes) || !permitted(values) || len(i.series) >= maxSeries {
			i.reporter.lose("measurement", 1)
			return
		}
		found = &series{values: slices.Clone(values)}
		i.series[key] = found
	}
	change(found)
}

// metric returns the measurement in the form of OpenTelemetry. The lock is held.
func (i *instrument) metric(now time.Time) metric {
	content := metric{Name: "mycelvion." + i.reporter.component + "." + i.Name, Unit: i.Unit}
	started, taken := nanoseconds(i.reporter.started), nanoseconds(now)
	var numbers []numberPoint
	var times []rangePoint
	for _, key := range slices.Sorted(maps.Keys(i.series)) {
		each := i.series[key]
		attributes := make([]attribute, len(each.values))
		for index, value := range each.values {
			attributes[index] = attribute{string(i.Attributes[index]), text(value)}
		}
		switch i.Form {
		case counter:
			numbers = append(numbers, numberPoint{
				Attributes: attributes, Started: started, Taken: taken, Whole: whole(each.total),
			})
		case level:
			numbers = append(numbers, numberPoint{Attributes: attributes, Taken: taken, Decimal: new(each.number)})
		case timer:
			times = append(times, rangePoint{
				Attributes: attributes, Started: started, Taken: taken,
				Count: whole(each.total), Sum: each.number, Ranges: wholes(each.ranges), Bounds: bounds,
			})
		}
	}
	switch i.Form {
	case counter:
		content.Sum = &sum{Points: numbers, Temporality: sinceStart, Monotonic: true}
	case level:
		content.Gauge = &gauge{Points: numbers}
	case timer:
		content.Histogram = &histogram{Points: times, Temporality: sinceStart}
	}
	return content
}

// measurements returns the state of everything that was measured.
func (r *Reporter) measurements(now time.Time) []metric {
	r.mu.Lock()
	defer r.mu.Unlock()
	var found []metric
	if len(r.lost) > 0 {
		found = append(found, r.losses(now))
	}
	for _, name := range slices.Sorted(maps.Keys(r.instruments)) {
		if each := r.instruments[name]; len(each.series) > 0 {
			found = append(found, each.metric(now))
		}
	}
	return found
}
