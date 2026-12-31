// The work that the engine gives to K07.

package engine

import (
	"context"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/run"
)

const (
	// mostAdvances bounds how many runs advance at a time; the others wait in the queue of the engine.
	mostAdvances = 20
	// mostLoops is how many loops stay in memory. Of a run that is not among them the engine sends the
	// history again.
	mostLoops = 1000
	// polls is how many questions for work are open at a time, for loops and for advances each. The companion
	// of the engine takes 64 of all.
	polls = 4
	// stopTime is how long the end of the unit waits for runs that are advancing.
	stopTime = 5 * time.Second
)

// Work lets every run that goes on advance, from when the unit is ready for the first time until it ends.
// When the engine does not take K07 any more, e.g. because of its version, the unit ends.
func (e *Engine) Work(base *unit.Base, advance run.Advance) {
	worker.SetStickyWorkflowCacheSize(mostLoops)
	e.working.Add(1)
	base.Go("runs", func(ctx context.Context) error {
		defer e.working.Done()
		if err := base.Ready(ctx); err != nil {
			return err
		}
		hands := worker.New(e.client, queue, worker.Options{
			MaxConcurrentActivityExecutionSize: mostAdvances,
			MaxConcurrentActivityTaskPollers:   polls,
			MaxConcurrentWorkflowTaskPollers:   polls,
			WorkerStopTimeout:                  stopTime,
		})
		hands.RegisterWorkflowWithOptions(keepGoing, workflow.RegisterOptions{Name: loopName})
		hands.RegisterActivityWithOptions(e.advancing(advance), activity.RegisterOptions{Name: advanceName})
		stop := make(chan any)
		defer context.AfterFunc(ctx, func() { close(stop) })()
		return hands.Run(stop)
	})
}

// advancing answers the engine for a run. Why a run cannot go on now stands in the log of K07; the engine
// gets the code alone and calls again later.
func (e *Engine) advancing(advance run.Advance) func(context.Context, string) (answer, error) {
	return func(ctx context.Context, id string) (answer, error) {
		next, err := advance(ctx, id)
		if err != nil {
			e.log.Warn("a run cannot go on now", "run", id, "error", err)
			return answer{}, temporal.NewApplicationErrorWithOptions(
				e.catalogue.From(err).Code, "", temporal.ApplicationErrorOptions{
					Category: temporal.ApplicationErrorCategoryBenign,
				})
		}
		return answer{Ended: next.Ended, Until: next.Until}, nil
	}
}
