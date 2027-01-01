// Storing what became of an action, also when the instance that has sent it does not come back (K11 LLD 4).

package execution

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// pause is the time between two attempts to store an outcome.
const pause = 500 * time.Millisecond

// store stores an outcome. It tries again as long as it has time: only this instance knows what the tool has
// said, and without it a person would have to find out. When the outcome is there already, because the answer
// to the first attempt was lost or somebody else was faster, that one counts.
func (e *Executor) store(ctx context.Context, settled Execution) (Execution, error) {
	for {
		stored, err := e.Records.Settle(ctx, settled)
		if errors.Is(err, declaration.ErrOvertaken) {
			if stored, _, err = e.Records.Known(ctx, settled.Caller, settled.Key); err != nil {
				return stored, err
			}
		}
		if err == nil {
			if settled.isDenied(stored) {
				e.Log.ErrorContext(ctx, "an outcome is in doubt", "run", settled.Declared.Run,
					"execution", settled.ID, "token", settled.Declared.Token.ID, "guardian", settled.Guardian,
					"answered", settled.State, "stored", stored.State, "error", ErrContradiction)
			}
			return stored, nil
		}
		select {
		case <-ctx.Done():
			// It is about to end as one that nobody knows. Whoever has to find out can read here what it was.
			e.Log.ErrorContext(ctx, "an outcome is lost", "run", settled.Declared.Run, "execution", settled.ID,
				"state", settled.State, "error", err)
			return Execution{}, err
		case <-time.After(pause):
		}
	}
}

// Finish settles the executions whose instance has stopped on the way. K19 knows whether the action token was
// used. If it was not, nobody can use it any more and nothing was sent; if it was, nobody knows. Without an
// answer of K19 the execution waits for the next time.
func (e *Executor) Finish(ctx context.Context) error {
	left, err := e.Records.Abandoned(ctx, e.Now())
	if err != nil {
		return err
	}
	var failures []error
	for _, each := range left {
		if err := e.finish(ctx, each); err != nil {
			failures = append(failures, fmt.Errorf("execution %s: %w", each.ID, err))
		}
	}
	return errors.Join(failures...)
}

// finish settles one of them, in the run it belongs to.
func (e *Executor) finish(ctx context.Context, left Execution) error {
	call := callctx.NewCall(left.Declared.Purpose)
	call.Run = left.Declared.Run
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	used, err := e.Tokens.Spent(ctx, left.Declared.Token.ID)
	if err != nil {
		return err
	}
	settled := left.unsent(declaration.NotExecuted)
	if used {
		settled = left.lost(declaration.Internal)
	}
	settled.Ended = e.Now()
	if _, err := e.Records.Settle(ctx, settled); err != nil && !errors.Is(err, declaration.ErrOvertaken) {
		return err
	}
	return nil
}
