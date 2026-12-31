// Patience: a request to K09 is made again for as long as K09 cannot take it. So no item is passed over,
// whatever K09 waits for itself.

package syncs

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// The pauses between two attempts: the first one, and the longest one.
const (
	firstPause   = 5 * time.Second
	longestPause = time.Minute
)

// patiently makes a request until K09 answers it. K09 is away, halted or has too much work otherwise.
func (r *run) patiently(ctx context.Context, request func(ctx context.Context) error) error {
	for pause := min(firstPause, r.Interval); ; pause = min(2*pause, longestPause, r.Interval) {
		err := r.ask(ctx, request)
		answer, isProblem := problem.As(err)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if !isProblem || !passes(answer) {
			r.status.goesOn()
			return err
		}
		if r.status.waits(answer) {
			r.Log.WarnContext(ctx, "k09 takes nothing at the moment", "code", answer.Code, "error", err)
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(max(pause, answer.RetryAfter)):
		}
	}
}

// ask makes a request once, unless a halt covers it.
func (r *run) ask(ctx context.Context, request func(ctx context.Context) error) error {
	if halted := r.Gate.Check(r.call); halted != nil {
		return halted
	}
	ctx, end := callctx.With(ctx, r.call)
	defer end()
	return request(ctx)
}

// passes reports whether the same request can succeed later.
func passes(answer *problem.Problem) bool {
	return answer.Class == problem.Halted ||
		answer.Class == problem.Unavailable && !answer.HasReason("unavailable.not_built")
}
