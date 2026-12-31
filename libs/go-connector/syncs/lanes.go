// Several items at a time. What belongs to one item happens one after the other.

package syncs

import (
	"context"
	"hash/maphash"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
)

// queued is how many tasks may wait in a lane.
const queued = 8

// task is what a sync has to do about an item.
type task struct {
	connector.Change
	// held says that K09 has the item, and version says in which version. Without it nobody knows whether K09
	// has it.
	held    bool
	version string
	// onlyRights says that only its readers are wanted.
	onlyRights bool
}

// lanes do tasks, several at a time. All tasks of an item go to the same lane, so they are done in their
// order.
type lanes struct {
	queues  []chan task
	seed    maphash.Seed
	pending sync.WaitGroup
}

// work opens lanes, lets a function fill them, and waits until everything is done. The first error that is
// about more than one item ends all of it.
func (r *run) work(ctx context.Context, fill func(ctx context.Context, lanes *lanes) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	open := &lanes{queues: make([]chan task, r.AtATime), seed: maphash.MakeSeed()}
	var workers sync.WaitGroup
	for index := range open.queues {
		queue := make(chan task, queued)
		open.queues[index] = queue
		workers.Go(func() {
			for each := range queue {
				if ctx.Err() == nil {
					if err := r.one(ctx, each); err != nil {
						stop(err)
					}
				}
				open.pending.Done()
			}
		})
	}
	err := fill(ctx, open)
	for _, queue := range open.queues {
		close(queue)
	}
	workers.Wait()
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

// add hands a task to the lane of its item, as soon as there is room.
func (l *lanes) add(ctx context.Context, next task) error {
	lane := maphash.String(l.seed, next.ID) % uint64(len(l.queues))
	l.pending.Add(1)
	select {
	case l.queues[lane] <- next:
		return nil
	case <-ctx.Done():
		l.pending.Done()
		return context.Cause(ctx)
	}
}

// settle waits until everything is done that was added so far.
func (l *lanes) settle(ctx context.Context) error {
	l.pending.Wait()
	return context.Cause(ctx)
}
