// The search for people who have left without K12 having heard of it (K12 LLD 3.6).

package retention

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
)

// rhythm is how many nights lie between two comparisons.
const rhythm = 7

// compare asks K02 about everybody with a personal store and notes who has left. An event can be missing:
// after a restore, after a long outage, or because the store was written just after its person had left.
// A note from the future would wait for its time, so it counts as none and gets the time of now. Nothing is
// destroyed here, and somebody of whom K02 knows nothing, or nothing clear, is only counted.
func (k *Keeper) compare(ctx context.Context, now time.Time) error {
	if !k.due(now) {
		return nil
	}
	owners, err := k.Store.Owners(ctx, now)
	if err != nil {
		return err
	}
	strangers := 0
	for _, each := range owners {
		standing, err := k.People.Standing(ctx, each.Person, now, 0)
		switch {
		case errors.Is(err, identity.ErrUnknown), errors.Is(err, identity.ErrUnclear):
			strangers++
		case err != nil:
			return err
		case standing != identity.Present && !each.Noted:
			// The 30 days begin now, not when K02 says: after a restore it can be wrong about somebody who
			// is there, and then there is time until it knows better.
			if err := k.Store.Miss(ctx, each.Person, now); err != nil {
				return err
			}
		}
	}
	k.compared(now, strangers)
	return nil
}

// due reports whether the comparison has its turn: in the first night after a start, then every week, and
// every night as long as K02 does not know somebody. A night that is tried again does not repeat it.
func (k *Keeper) due(now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	tonight := deletions.Night(now)
	if k.strangers > 0 {
		return k.complete.Before(tonight)
	}
	return k.complete.Before(tonight.AddDate(0, 0, 1-rhythm))
}

// compared remembers what a comparison has found that got through to the end.
func (k *Keeper) compared(at time.Time, strangers int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.complete, k.strangers = at, strangers
}

// met remembers that K02 does not know somebody, so that the comparison of this night counts them all.
func (k *Keeper) met() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.strangers = max(k.strangers, 1)
}

// unknown says in the health report that there are personal stores of people whom K02 does not know.
func (k *Keeper) unknown() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.strangers == 0 {
		return nil
	}
	return fmt.Errorf("K02 knows nothing clear about %d people who have a personal store", k.strangers)
}
