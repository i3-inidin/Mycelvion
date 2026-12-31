// What the unit does beside its requests.

package main

import (
	"context"
	"time"
)

// sweepPause is the time between two rounds.
const sweepPause = time.Minute

// sweep removes every minute what is over, until the context ends. A failure is reported, and the work
// comes again with the next round: nobody can use what is over in the meantime.
func sweep(ctx context.Context, report func(err error), work ...func(ctx context.Context) error) error {
	for {
		for _, remove := range work {
			if err := remove(ctx); err != nil && ctx.Err() == nil {
				report(err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(sweepPause):
		}
	}
}
