// Access to the clock and the refresh functions for tests outside the package.

package identity

import (
	"context"
	"time"
)

// SetClock replaces the clock of the trust.
func (t *Trust) SetClock(now func() time.Time) { t.now = now }

// RefreshLists loads the lists now instead of at the next interval.
func (t *Trust) RefreshLists(ctx context.Context) error { return t.refreshLists(ctx) }

// RefreshBundle loads the bundle now instead of at the next interval.
func (t *Trust) RefreshBundle(ctx context.Context) error { return t.refreshBundle(ctx) }

// SetSource replaces where trust material comes from.
func (t *Trust) SetSource(source Source) { t.source = source }
