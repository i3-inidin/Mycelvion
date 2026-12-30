// The comparison: what has happened in the last hour with the same hour of the days before.

package deviations

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"
)

const (
	// hour is the time whose events count.
	hour = time.Hour
	day  = 24 * time.Hour
	// days is how many days before are compared, fewest how many of them must have reports.
	days, fewest = 7, 3
	// rest is how long a subject is left alone after a finding, and the step in which the time grows whose
	// events count again.
	rest = 5 * time.Minute
)

// Source knows what the units have reported.
type Source interface {
	// Errors returns the errors of a length of time that ends with a moment.
	Errors(ctx context.Context, until time.Time, length time.Duration) ([]Tally, error)
	// Heard reports whether any unit has reported in a length of time that ends with a moment.
	Heard(ctx context.Context, until time.Time, length time.Duration) (bool, error)
}

// Teller tells others about a finding. After an error it hears of the same thing again.
type Teller interface {
	Tell(ctx context.Context, finding Finding) error
}

// Finding says that something was refused or has failed far more often than usual.
type Finding struct {
	Subject
	// Code is the error code that came most often.
	Code string
	// Events have happened in the last Window. Usual is the average of the same time on the days before,
	// and Deviation says by how many standard deviations there are more.
	Events, Usual, Deviation float64
	Window                   time.Duration
}

// Limits say what a finding is: at least so many events, and at least so many standard deviations.
type Limits struct {
	Events, Deviation float64
}

// Detector compares again and again and tells what it finds.
type Detector struct {
	source Source
	teller Teller
	limits Limits
	log    *slog.Logger
	// told has the times of the last findings. The events before them count no more: K14 must learn within
	// the observation of a halt whether something goes on, and not what happened before (K14 LLD 3.4).
	told map[Subject]time.Time

	mu    sync.Mutex
	days  int
	fault error
}

// New returns a detector that has compared nothing yet.
func New(source Source, teller Teller, limits Limits, log *slog.Logger) *Detector {
	return &Detector{source: source, teller: teller, limits: limits, log: log, told: map[Subject]time.Time{}}
}

// Run compares until the unit ends.
func (d *Detector) Run(ctx context.Context, pause time.Duration) error {
	for {
		if err := d.Look(ctx, time.Now()); err != nil && ctx.Err() == nil {
			d.log.Warn("comparison failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// Days returns how many of the last seven days the last comparison could use. With fewer than three it
// finds nothing.
func (d *Detector) Days() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.days
}

// Fault says why the last comparison failed, or nil.
func (d *Detector) Fault() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fault
}

// Look compares once and tells what it finds.
func (d *Detector) Look(ctx context.Context, now time.Time) error {
	before, err := d.before(ctx, now)
	if err == nil && len(before) >= fewest {
		err = d.look(ctx, now, before)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.days, d.fault = len(before), err
	return err
}

// before returns the same moment of the days before on which units have reported.
func (d *Detector) before(ctx context.Context, now time.Time) ([]time.Time, error) {
	var moments []time.Time
	for number := range days {
		moment := now.Add(-day * time.Duration(number+1))
		heard, err := d.source.Heard(ctx, moment, hour)
		if err != nil {
			return nil, err
		}
		if heard {
			moments = append(moments, moment)
		}
	}
	return moments, nil
}

// look compares every subject over the time in which its events count.
func (d *Detector) look(ctx context.Context, now time.Time, before []time.Time) error {
	maps.DeleteFunc(d.told, func(_ Subject, last time.Time) bool { return now.Sub(last) >= hour })
	windows := []time.Duration{hour}
	for subject := range d.told {
		if window := d.window(subject, now); window > 0 {
			windows = append(windows, window)
		}
	}
	slices.Sort(windows)
	var faults []error
	for _, window := range slices.Compact(windows) {
		findings, err := d.compare(ctx, now, window, before)
		if err != nil {
			return err
		}
		for _, finding := range findings {
			if err := d.teller.Tell(ctx, finding); err != nil {
				faults = append(faults, err)
				continue
			}
			d.told[finding.Subject] = now
		}
	}
	return errors.Join(faults...)
}

// window returns the length of time in which the events of a subject count.
func (d *Detector) window(subject Subject, now time.Time) time.Duration {
	last, told := d.told[subject]
	if !told {
		return hour
	}
	return now.Sub(last).Truncate(rest)
}

// compare returns the findings about the subjects whose events count in this window.
func (d *Detector) compare(
	ctx context.Context, now time.Time, window time.Duration, before []time.Time,
) ([]Finding, error) {
	tallies, err := d.source.Errors(ctx, now, window)
	if err != nil {
		return nil, err
	}
	many := sorted(tallies)
	maps.DeleteFunc(many, func(subject Subject, found *total) bool {
		return found.events < d.limits.Events || d.window(subject, now) != window
	})
	if len(many) == 0 {
		return nil, nil
	}
	usual := map[Subject][]float64{}
	for _, moment := range before {
		tallies, err := d.source.Errors(ctx, moment, window)
		if err != nil {
			return nil, err
		}
		earlier := sorted(tallies)
		for subject := range many {
			number := 0.0
			if found := earlier[subject]; found != nil {
				number = found.events
			}
			usual[subject] = append(usual[subject], number)
		}
	}
	var findings []Finding
	for subject, found := range many {
		average, deviations := deviation(found.events, usual[subject])
		if deviations >= d.limits.Deviation {
			findings = append(findings, Finding{subject, found.mostly(), found.events, average, deviations, window})
		}
	}
	slices.SortFunc(findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Dimension, b.Dimension), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Metric, b.Metric))
	})
	return findings, nil
}
