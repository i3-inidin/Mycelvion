// The one workflow that the engine knows. All runs of all definitions use it; what their steps do is
// decided in K07.

package engine

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	// loopName and advanceName are the names in the engine. Runs that wait in the engine when K07 gets a
	// new version go on with the loop of this name: a loop that asks the engine for other things, or in
	// another order, gets a new name, and the old one stays as long as runs can use it.
	loopName, advanceName = "run", "advance"
	// news is the signal that a run has a reason to go on before its time.
	news = "news"
	// mostRounds bounds the history that the engine keeps for one run; then it begins a new one.
	mostRounds = 200
	// advanceTime bounds how long a run may take to advance. When K07 ends in the middle, the engine calls
	// again after this time.
	advanceTime = time.Minute
	// shortest is the shortest time to wait, so that clocks which differ make no loop without a pause.
	shortest = time.Second
)

// answer is what an advance tells the engine. It is part of the history.
type answer struct {
	Ended bool      `json:"ended,omitempty"`
	Until time.Time `json:"until,omitzero"`
}

// keepGoing lets a run advance, waits until its time or until there is news, and begins again.
func keepGoing(ctx workflow.Context, id string) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: advanceTime,
		// As long as K07 cannot work, the run stands still and nothing is lost. These are not second
		// attempts of a step: whether one may have another is decided by the run itself (ADR-0034).
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute,
		},
	})
	signals := workflow.GetSignalChannel(ctx, news)
	for range mostRounds {
		// An advance sees everything that has happened before it, so older news is answered by it.
		read(signals)
		var next answer
		if err := workflow.ExecuteActivity(ctx, advanceName, id).Get(ctx, &next); err != nil {
			return err
		}
		if next.Ended {
			read(signals)
			return nil
		}
		wait(ctx, signals, next.Until)
	}
	read(signals)
	return workflow.NewContinueAsNewError(ctx, loopName, id)
}

// read takes all news that is there.
func read(signals workflow.ReceiveChannel) {
	for there := true; there; {
		there = signals.ReceiveAsync(nil)
	}
}

// wait returns at the given time or when there is news.
func wait(ctx workflow.Context, signals workflow.ReceiveChannel, until time.Time) {
	ctx, stop := workflow.WithCancel(ctx)
	defer stop()
	first := workflow.NewSelector(ctx)
	first.AddReceive(signals, func(arrived workflow.ReceiveChannel, _ bool) { arrived.Receive(ctx, nil) })
	if !until.IsZero() {
		timer := workflow.NewTimer(ctx, max(until.Sub(workflow.Now(ctx)), shortest))
		first.AddFuture(timer, func(workflow.Future) {})
	}
	first.Select(ctx)
}
