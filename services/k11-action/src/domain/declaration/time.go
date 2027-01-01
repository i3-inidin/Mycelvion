// How long a decision takes at the most.

package declaration

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

// longest is how long a decision or a dry run takes at the most when the caller sets no earlier limit.
const longest = 30 * time.Second

// finishing is how long K11 has after that to store a decision that is proven, or to let go of one that has failed.
const finishing = 3 * time.Second

// ErrLate says that the time for a decision was over before there was one.
var ErrLate = errors.New("the time for the decision is over")

// until returns when a decision that begins now has ended and is stored at the latest. Nobody else may begin
// before.
func until(ctx context.Context, now time.Time) time.Time {
	latest := now.Add(longest)
	if end, limited := ctx.Deadline(); limited && end.Before(latest) {
		latest = end
	}
	return latest.Add(finishing)
}

// inTime returns the context for a decision that begins now. Everybody who is asked learns when it ends.
func inTime(ctx context.Context) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	if end := time.Now().Add(longest); call.Deadline.IsZero() || end.Before(call.Deadline) {
		call.Deadline = end
	}
	return callctx.With(ctx, call)
}

// late returns the error for which there is no decision, and says so when its time was over.
func late(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrLate, err)
	}
	return err
}
