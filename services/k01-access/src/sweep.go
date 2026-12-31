// What the unit does beside its requests.

package main

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

// sweeps removes what is over, again and again, as long as the unit runs.
func sweeps(base *unit.Base, name string, pause time.Duration, work ...func(ctx context.Context) error) {
	base.Go(name, func(ctx context.Context) error {
		report := func(err error) { base.Log.Warn("what is over is still there", "error", err) }
		return sweep(ctx, pause, report, work...)
	})
}

// sweep does so until the context ends. A failure is reported, and the work comes again with the next
// round: nobody can use what is over in the meantime.
func sweep(
	ctx context.Context, pause time.Duration, report func(err error), work ...func(ctx context.Context) error,
) error {
	for {
		for _, remove := range work {
			if err := remove(ctx); err != nil && ctx.Err() == nil {
				report(err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(pause):
		}
	}
}
