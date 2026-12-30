// Package telemetry reports what a unit does to the observability component (K15): measurements, the
// steps of runs, and log lines, as OpenTelemetry messages (OTLP over HTTP with JSON). Only names on a
// closed list leave a unit, never content (K15 LLD 2). Every unit carries this package, also those that
// hold keys and evidence, so it needs nothing but the standard library.
package telemetry

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxWaiting bounds the steps and the log lines that wait for the collector.
const maxWaiting = 5000

// Source says which unit reports.
type Source struct {
	Installation string
	Workload     string
	Version      string
}

// Reporter collects what a unit reports until it is sent. A nil Reporter accepts everything and keeps
// nothing, so that a unit without a collector and code under test work the same way.
type Reporter struct {
	source []attribute
	// component is the number of the component, which is in the names of all measurements.
	component string
	started   time.Time
	// wake ends the pause between two reports when a full batch waits.
	wake chan struct{}

	mu          sync.Mutex
	instruments map[string]*instrument
	before      []func()
	steps       queue[span]
	lines       queue[logRecord]
	lost        map[string]int64
	failure     error
}

// New returns the reporter of a unit that starts now.
func New(source Source) *Reporter {
	number, _, _ := strings.Cut(source.Workload, "-")
	return &Reporter{
		source: []attribute{
			{"service.namespace", text("mycelvion")},
			{"service.name", text(source.Workload)},
			{"service.version", text(source.Version)},
			{"service.instance.id", text(rand.Text())},
			{"mycelvion.installation", text(source.Installation)},
		},
		component:   number,
		started:     time.Now(),
		wake:        make(chan struct{}, 1),
		instruments: map[string]*instrument{},
		steps:       queue[span]{limit: maxWaiting},
		lines:       queue[logRecord]{limit: maxWaiting},
		lost:        map[string]int64{},
	}
}

// contextKey is the key of a reporter in a context.
type contextKey struct{}

// With returns a context that carries the reporter.
func With(ctx context.Context, reporter *Reporter) context.Context {
	return context.WithValue(ctx, contextKey{}, reporter)
}

// From returns the reporter a context carries, or nil.
func From(ctx context.Context) *Reporter {
	reporter, _ := ctx.Value(contextKey{}).(*Reporter)
	return reporter
}

// Failure returns why the last report did not reach the collector, or nil.
func (r *Reporter) Failure() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failure
}

// lose counts what the collector will never see. The lock is held.
func (r *Reporter) lose(kind string, count int) {
	r.lost[kind] += int64(count)
}

// losses returns what was lost so far as a measurement of its own. The lock is held.
func (r *Reporter) losses(now time.Time) metric {
	counted := &instrument{
		description: description{Name: "telemetry.lost", Form: counter, Unit: "1", Attributes: []Name{Kind}},
		reporter:    r, series: map[string]*series{},
	}
	for _, kind := range slices.Sorted(maps.Keys(r.lost)) {
		counted.series[kind] = &series{values: []string{kind}, total: r.lost[kind]}
	}
	return counted.metric(now)
}

// queue holds what waits to be sent. When it is full, what comes next is lost and counted: no unit
// stops its work because nobody takes its telemetry.
type queue[T any] struct {
	entries []T
	limit   int
}

// add appends an entry and reports whether there was room.
func (q *queue[T]) add(entry T) bool {
	if len(q.entries) >= q.limit {
		return false
	}
	q.entries = append(q.entries, entry)
	return true
}

// first returns up to n entries that wait longest. They stay in the queue.
func (q *queue[T]) first(n int) []T {
	return slices.Clone(q.entries[:min(n, len(q.entries))])
}

// remove takes the first n entries out.
func (q *queue[T]) remove(n int) {
	q.entries = slices.Delete(q.entries, 0, n)
}
