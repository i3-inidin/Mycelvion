// Work that goes on as long as the unit runs.

package runs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// idle is the pause when there is nothing to do.
const idle = 500 * time.Millisecond

// rounds does the same again and again, and knows why it does not work at the moment.
type rounds struct {
	// what waits when it does not work.
	what string
	log  *slog.Logger

	mu     sync.Mutex
	reason error
}

// run goes on at once after a round that had something to do, otherwise after a pause.
func (r *rounds) run(ctx context.Context, round func() (busy bool, err error)) {
	for ctx.Err() == nil {
		busy, err := round()
		if ctx.Err() == nil {
			r.note(err)
		}
		if busy && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(idle):
		}
	}
}

// note keeps the result of a round, and logs the first failure.
func (r *rounds) note(reason error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if reason != nil && r.reason == nil {
		r.log.Warn(r.what+" wait", "error", reason)
	}
	r.reason = reason
}

// waiting returns why the work waits; it is a notice for the health report.
func (r *rounds) waiting() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reason == nil {
		return nil
	}
	return fmt.Errorf("they wait: %w", r.reason)
}
