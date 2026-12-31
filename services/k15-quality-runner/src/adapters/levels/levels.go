// Package levels tells K15 how the pilot targets stand after the last completed run of every test set, so
// that an alert and a dashboard can show it (K15 LLD 3 and 4.4).
package levels

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

// pause is the time between two looks at the runs.
const pause = time.Minute

// Records has the runs; postgres.Records does. What does not exist is running.ErrUnknown.
type Records interface {
	// Completed returns the last completed run of a test set.
	Completed(ctx context.Context, area wire.Area, testSet string) (running.Run, error)
	// First returns when the first run of a test set began.
	First(ctx context.Context, area wire.Area, testSet string) (time.Time, error)
}

// Levels has what the reports say.
type Levels struct {
	records  Records
	settings running.Settings
	log      *slog.Logger

	share, faults, latency, met, age telemetry.Gauge

	mu sync.Mutex
	// standings are those of the last look; none when it failed.
	standings []standing
}

// standing is how a test set stands.
type standing struct {
	testSet string
	// since is the end of the last completed run, or without one the beginning of the first run.
	since   time.Time
	results []judging.Result
}

// New prepares the measurements. They are set before every report of the unit.
func New(
	reporter *telemetry.Reporter, records Records, settings running.Settings, log *slog.Logger,
) *Levels {
	made := &Levels{
		records: records, settings: settings, log: log,
		share:  reporter.Gauge("quality.share", "1", telemetry.TestSet, telemetry.Kind),
		faults: reporter.Gauge("quality.faults", "{fault}", telemetry.TestSet, telemetry.Kind),
		latency: reporter.Gauge("quality.latency", "s",
			telemetry.TestSet, telemetry.Kind, telemetry.QuestionClass),
		met: reporter.Gauge("quality.met", "{target}",
			telemetry.TestSet, telemetry.Kind, telemetry.QuestionClass),
		age: reporter.Gauge("quality.age", "s", telemetry.TestSet),
	}
	reporter.Before(made.report)
	return made
}

// Work looks at the runs until the unit ends. When it cannot see them, K15 gets nothing, because an old
// number looks like the current one.
func (l *Levels) Work(ctx context.Context) error {
	for {
		found, err := l.look(ctx)
		if err != nil && ctx.Err() == nil {
			l.log.WarnContext(ctx, "nobody can see how the pilot targets stand", "error", err)
		}
		l.mu.Lock()
		l.standings = found
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// look reads how all test sets stand. One that was never run has no standing.
func (l *Levels) look(ctx context.Context) ([]standing, error) {
	var found []standing
	for _, set := range l.settings.Sets {
		area, now := wire.Area(set.Area), standing{testSet: set.Name}
		run, err := l.records.Completed(ctx, area, set.Name)
		switch {
		case err == nil:
			now.since, now.results = run.Ended, run.Results
		case errors.Is(err, running.ErrUnknown):
			now.since, err = l.records.First(ctx, area, set.Name)
		}
		if errors.Is(err, running.ErrUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found = append(found, now)
	}
	return found, nil
}

// report sets all levels anew, so that nothing stays of a run before the last one.
func (l *Levels) report() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, level := range []telemetry.Gauge{l.share, l.faults, l.latency, l.met, l.age} {
		level.Forget()
	}
	targets := judging.Targets(l.settings.Launched, time.Now())
	for _, each := range l.standings {
		l.age.Set(time.Since(each.since).Seconds(), each.testSet)
		for _, result := range each.results {
			l.set(each.testSet, result, targets)
		}
	}
}

// set sets the levels of a result. The target of today decides whether it is met.
func (l *Levels) set(testSet string, result judging.Result, targets []judging.Target) {
	name, timed := strings.CutSuffix(string(result.Metric), "_p95_ms")
	switch {
	case timed:
		l.latency.Set(result.Value/1000, testSet, name, string(result.Class))
	case result.Metric.IsShare():
		l.share.Set(result.Value/100, testSet, name)
	default:
		l.faults.Set(result.Value, testSet, name)
	}
	for _, target := range targets {
		if target.Metric != result.Metric || target.Class != result.Class {
			continue
		}
		met := 0.0
		if target.Met(result.Value) {
			met = 1
		}
		l.met.Set(met, testSet, name, string(result.Class))
	}
}
