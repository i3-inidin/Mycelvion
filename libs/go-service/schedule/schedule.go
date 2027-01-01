// Package schedule does the work of a unit that no request asks for, such as deletions that are due.
package schedule

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// retry is the pause between two attempts of work that the unit needs before it is ready.
const retry = 2 * time.Second

// Schedule does work as long as the unit runs. Each round is a run of its own, on the account of the
// component. While the gate is closed there is none, and a gate that closes ends the one under way.
type Schedule struct {
	base *unit.Base
	gate server.Gate
}

// New returns a schedule. The gate stops the work during a halt.
func New(base *unit.Base, gate server.Gate) *Schedule {
	return &Schedule{base, gate}
}

// Work is what a schedule does, for one purpose.
type Work struct {
	Name, Purpose string
	Do            func(ctx context.Context) error
}

// Repeat does the work now and again after every pause. When a round fails, the next one tries again.
func (s *Schedule) Repeat(work Work, pause time.Duration) {
	s.base.Go(work.Name, func(ctx context.Context) error {
		s.run(ctx, work, pause, func(error) bool { return false })
		return nil
	})
}

// Once does the work until it has succeeded once.
func (s *Schedule) Once(work Work) {
	s.base.Go(work.Name, func(ctx context.Context) error {
		s.run(ctx, work, retry, func(err error) bool { return err == nil })
		<-ctx.Done()
		return nil
	})
}

// run does the work until the context ends or a round is the last one. The log has the first failure of
// a row.
func (s *Schedule) run(ctx context.Context, work Work, pause time.Duration, last func(error) bool) {
	failing := false
	for ctx.Err() == nil {
		if done, err := s.round(ctx, work); done {
			if err != nil && !failing && ctx.Err() == nil {
				s.base.Log.Warn("background work has failed and will be tried again", "kind", work.Name, "error", err)
			}
			if failing = err != nil; last(err) {
				return
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

// round does the work once and reports whether the gate was open for it.
func (s *Schedule) round(ctx context.Context, work Work) (done bool, err error) {
	call := callctx.NewCall(work.Purpose)
	if s.gate.Check(call) != nil {
		return false, nil
	}
	ctx, end := server.WhileOpen(ctx, s.gate, call)
	defer end()
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	return true, work.Do(ctx)
}
