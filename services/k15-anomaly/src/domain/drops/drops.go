// Package drops watches what the collector of K15 had to take away from steps and log lines, because the
// contract k15.telemetry.v1 does not allow it (K15 LLD 2). The stores have a mark there, and nobody else
// looks for it.
package drops

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	// window is the time whose steps and lines count, pause the time between two looks.
	window = 10 * time.Minute
	pause  = 30 * time.Second
)

// Kind says what has lost something.
type Kind string

// The kinds, in the words with which the units count what they have lost (telemetry.lost).
const (
	Step Kind = "step"
	Line Kind = "line"
)

// Drop is how many records of a unit have lost something.
type Drop struct {
	Unit    string
	Kind    Kind
	Records float64
}

// Source knows the marks of the collector.
type Source interface {
	// Dropped returns what has lost something in a length of time that ends with a moment. When a store does
	// not answer, there is an error beside what the other one says.
	Dropped(ctx context.Context, until time.Time, length time.Duration) ([]Drop, error)
}

// Watch looks again and again.
type Watch struct {
	source Source
	log    *slog.Logger

	mu    sync.Mutex
	found []Drop
	fault error
}

// New returns a watch that has seen nothing yet.
func New(source Source, log *slog.Logger) *Watch {
	return &Watch{source: source, log: log}
}

// Run looks until the unit ends.
func (w *Watch) Run(ctx context.Context) error {
	for {
		w.Look(ctx, time.Now())
		if err := w.Fault(); err != nil && ctx.Err() == nil {
			w.log.Warn("nobody can see what the collector has taken away", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}

// Look asks once. What an earlier look has found counts no more, also when a store does not answer now: an
// old number looks like the current one.
func (w *Watch) Look(ctx context.Context, now time.Time) {
	found, err := w.source.Dropped(ctx, now, window)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.found, w.fault = found, err
}

// Found returns what the last look has found.
func (w *Watch) Found() []Drop {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.found
}

// Fault says why the last look could not see everything, or nil.
func (w *Watch) Fault() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fault
}
