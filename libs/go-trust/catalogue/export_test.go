// What tests need to see from inside the package.

package catalogue

import "context"

// Poll asks K03 once, without waiting for the next round of Run.
func (f *Follower) Poll(ctx context.Context) error { return f.poll(ctx) }
