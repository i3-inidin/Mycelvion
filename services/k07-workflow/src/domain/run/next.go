// Package run has the rules for runs of workflows. It knows neither the engine nor the database.
package run

import (
	"context"
	"time"
)

// Next says when somebody has to look at a run again that has advanced as far as it can.
type Next struct {
	// Ended says that the run is over.
	Ended bool
	// Until is when the run goes on by itself, e.g. because the time of a task is over. News for the run,
	// e.g. a decision, comes earlier. Without a time only news goes on with it.
	Until time.Time
}

// Advance takes a run as far as it can go now. After an error it is called again, and two callers can do it
// at the same time; nothing happens twice because of that.
type Advance func(ctx context.Context, id string) (Next, error)
