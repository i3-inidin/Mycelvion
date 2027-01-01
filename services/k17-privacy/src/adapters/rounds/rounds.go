// Package rounds does work in the background: again and again, as long as the unit runs. The health
// report of the unit says what a round has found or why it has failed.
package rounds

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// again is the longest pause after a round that has failed.
const again = time.Minute

// Work is one round. The notice is what somebody has to know even if the round has worked, e.g. that
// legal holds have to be reviewed; it is empty if there is nothing.
type Work func(ctx context.Context) (notice string, err error)

// rounds is work that comes again after a pause.
type rounds struct {
	name  string
	pause time.Duration
	work  Work
	log   *slog.Logger

	mu    sync.Mutex
	state error
}

// Start does the work from now on until the unit ends. The name says what the work is about, in the
// plural, e.g. "reviews of legal holds".
func Start(base *unit.Base, name string, pause time.Duration, work Work) {
	made := &rounds{name: name, pause: pause, work: work, log: base.Log}
	base.Health.AddNotice(name, made.last)
	base.Go(name, made.run)
}

// After returns work whose first round waits until something else is ready, which has a notice of its own.
func After(ready <-chan struct{}, work Work) Work {
	return func(ctx context.Context) (string, error) {
		select {
		case <-ready:
			return work(ctx)
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// run does one round after the other. A failure is logged once and not again before a round has worked; the
// next round then comes after a minute at the latest.
func (r *rounds) run(ctx context.Context) error {
	failing := false
	for ctx.Err() == nil {
		notice, err := r.work(ctx)
		if err != nil && !failing && ctx.Err() == nil {
			r.log.Warn(r.name+" wait", "error", err)
		}
		failing = err != nil
		r.keep(notice, err)
		pause := r.pause
		if failing {
			pause = min(pause, again)
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return nil
}

// keep remembers what the last round has brought.
func (r *rounds) keep(notice string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case err == nil && notice == "":
		r.state = nil
	case err == nil:
		r.state = errors.New(notice)
	case notice == "":
		r.state = fmt.Errorf("they wait: %w", err)
	default:
		r.state = fmt.Errorf("%s; they wait: %w", notice, err)
	}
}

// last returns what the last round has brought; nil if there is nothing to say.
func (r *rounds) last() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}
