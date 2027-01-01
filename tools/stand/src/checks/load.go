// Calls at a load that is known, and how long the answers to them take.

package checks

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"
)

// steady makes calls at a fixed pace, whether or not the ones before have their answer. Every call counts
// from the moment at which it was due, not from the one at which it could begin: otherwise a unit that is
// too slow would hide the queue before it.
func steady(ctx context.Context, every, lasts time.Duration, ask func(context.Context) error) []outcome {
	var (
		group    sync.WaitGroup
		outcomes = make([]outcome, lasts/every)
		first    = time.Now()
	)
	for index := range outcomes {
		due := first.Add(time.Duration(index) * every)
		if err := pass(ctx, time.Until(due)); err != nil {
			outcomes[index] = outcome{due, time.Now(), err}
			continue
		}
		group.Go(func() {
			err := ask(ctx)
			outcomes[index] = outcome{due, time.Now(), err}
		})
	}
	group.Wait()
	return outcomes
}

// crowded lets several callers ask at the same time, each one again as soon as it has its answer. A caller
// that is refused ends, because the values do not count any more.
func crowded(ctx context.Context, callers int, lasts time.Duration, ask func(context.Context) error) []outcome {
	var (
		group sync.WaitGroup
		each  = make([][]outcome, callers)
		end   = time.Now().Add(lasts)
	)
	for caller := range callers {
		group.Go(func() {
			for began := time.Now(); began.Before(end); began = time.Now() {
				err := ask(ctx)
				each[caller] = append(each[caller], outcome{began, time.Now(), err})
				if err != nil {
					return
				}
			}
		})
	}
	group.Wait()
	return slices.Concat(each...)
}

// refusals returns an error if a call did not get what it asked for. Leaving such a call out would make the
// values of a unit better that refuses what it cannot do in time.
func refusals(outcomes []outcome) error {
	found := finding{reasons: map[string]int{}}
	for _, each := range outcomes {
		if each.err != nil {
			found.failed++
			found.reasons[reason(each.err)]++
		}
	}
	if found.failed == 0 {
		return nil
	}
	return fmt.Errorf("%d of %d calls did not get what they asked for: %s", found.failed, len(outcomes), found.why())
}

// reading is what one round says about an operation.
type reading struct {
	// paced has the times of the calls at the fixed pace, and full those with many callers, the shortest first.
	paced, full []time.Duration
	// perSecond is how many answers many callers got in a second.
	perSecond float64
}

// newReading sorts the outcomes of a round, of which none is a refusal.
func newReading(paced, many []outcome) (reading, error) {
	if len(paced) == 0 || len(many) == 0 {
		return reading{}, errors.New("there was no call")
	}
	first, last := many[0].began, many[0].ended
	for _, each := range many {
		if each.began.Before(first) {
			first = each.began
		}
		if each.ended.After(last) {
			last = each.ended
		}
	}
	return reading{durations(paced), durations(many), float64(len(many)) / last.Sub(first).Seconds()}, nil
}

// durations returns how long the calls took, the shortest first.
func durations(outcomes []outcome) []time.Duration {
	took := make([]time.Duration, len(outcomes))
	for index, each := range outcomes {
		took[index] = each.ended.Sub(each.began)
	}
	slices.Sort(took)
	return took
}

// percentile returns the time within which a share of the calls had their answer.
func percentile(took []time.Duration, share float64) time.Duration {
	return took[int(math.Ceil(share*float64(len(took))))-1]
}
