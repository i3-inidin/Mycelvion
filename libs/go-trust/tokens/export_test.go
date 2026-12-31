// What tests need to see from inside the package.

package tokens

import (
	"context"
	"time"
)

// Poll reads the list once, without waiting for the next round of Run.
func (r *Revocations) Poll(ctx context.Context) error { return r.poll(ctx) }

// SetClock gives the list a clock of the test.
func (r *Revocations) SetClock(now func() time.Time) { r.now = now }
