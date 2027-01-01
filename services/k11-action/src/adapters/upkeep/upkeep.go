// Package upkeep does what no call asks for: it ends attempts and referrals whose time is over (K11 LLD 3.4
// and 3.5) and executions that nobody finishes (4), and deletes what K11 does not need any more (6.2).
package upkeep

import (
	"context"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	// often is the time between two looks for what is over. A second attempt waits for it.
	often = 2 * time.Second
	// seldom is the time between two cleanings.
	seldom = 10 * time.Minute
)

// Records ends and deletes; postgres.Records does.
type Records interface {
	Expire(ctx context.Context) error
	Clean(ctx context.Context) error
}

// Attach works as long as the unit runs.
func Attach(base *unit.Base, records Records) {
	base.Go("expiry", Repeat(often, base.Log, "expiry", records.Expire))
	base.Go("cleaning", Repeat(seldom, base.Log, "cleaning", records.Clean))
}

// Executor settles what an instance has left behind that has stopped while it sent an action; execution.Executor does.
type Executor interface {
	Finish(ctx context.Context) error
}

// Finish has an executor do that as long as the unit runs.
func Finish(base *unit.Base, executor Executor) {
	base.Go("abandoned executions", Repeat(often, base.Log, "abandoned executions", executor.Finish))
}

// Repeat returns a job that does something after every pause until the unit ends. When it begins to fail,
// the log says so once.
func Repeat(
	pause time.Duration, log *slog.Logger, kind string, do func(ctx context.Context) error,
) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		failing := false
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(pause):
			}
			err := do(ctx)
			if err != nil && !failing && ctx.Err() == nil {
				log.Warn("upkeep fails and is tried again", "kind", kind, "error", err)
			}
			failing = err != nil
		}
	}
}
