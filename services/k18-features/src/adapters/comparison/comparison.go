// Package comparison keeps the switches in line with the release and with the evidence chain as long as
// the unit runs (K18 LLD part 2, 4.5).
package comparison

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	// purpose is that of everything K18 does with the switches without a person.
	purpose = "system.feature-state"
	// firstPause is the time between two attempts until one has succeeded.
	firstPause = 2 * time.Second
)

// errNone is the reason until the first comparison has succeeded.
var errNone = errors.New("the switches are not compared with the evidence chain yet")

// Comparison compares again and again.
type Comparison struct {
	board *switches.Switchboard
	pause time.Duration
	log   *slog.Logger

	mu sync.Mutex
	// first is true as soon as one comparison has succeeded, fault is what was wrong with the last one.
	first bool
	fault error
}

// New returns a comparison that has not taken place yet. The pause is the time between two of them.
func New(board *switches.Switchboard, pause time.Duration, log *slog.Logger) *Comparison {
	return &Comparison{board: board, pause: pause, log: log}
}

// Attach compares as long as the unit runs. The unit is ready after the first comparison; later ones
// that fail are a notice, because the evidence chain is missing then and nobody can change a switch.
func (c *Comparison) Attach(base *unit.Base) {
	base.Health.Add("state of the features", c.Current)
	base.Health.AddNotice("comparison of the features", c.Fault)
	base.Go("comparison of the features", c.run)
}

// Current returns an error until the state is known to be that of the evidence chain.
func (c *Comparison) Current() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.first:
		return nil
	case c.fault != nil:
		return fmt.Errorf("%w: %w", errNone, c.fault)
	}
	return errNone
}

// Fault returns why the last comparison did not succeed.
func (c *Comparison) Fault() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fault
}

// run compares until the context ends.
func (c *Comparison) run(ctx context.Context) error {
	for ctx.Err() == nil {
		err := c.round(ctx)
		if ctx.Err() == nil {
			c.note(err)
		}
		pause := c.pause
		if c.Current() != nil {
			pause = firstPause
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return nil
}

// round compares once. The first time after a start it also takes over the catalogue of the release.
func (c *Comparison) round(ctx context.Context) error {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	if c.Current() != nil {
		return c.board.Adopt(ctx)
	}
	return c.board.Compare(ctx)
}

// note keeps the outcome. Only the first failure in a row is worth a line in the log.
func (c *Comparison) note(fault error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fault != nil && c.fault == nil {
		c.log.Warn("features not compared with the evidence chain", "error", fault)
	}
	c.fault, c.first = fault, c.first || fault == nil
}
