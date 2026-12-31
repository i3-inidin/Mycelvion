// The search for people who have left without K12 having heard of it (K12 LLD 3.6).

package retention

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/identity"
)

// rhythm is how often K02 is asked about everybody with a personal store.
const rhythm = 7 * day

// compare asks K02 about everybody with a personal store and notes who has left. An event can be missing:
// after a restore, after a long outage, or because the store was written just after its person had left.
// Nothing is destroyed here, and somebody whom K02 does not know is only counted.
func (k *Keeper) compare(ctx context.Context, now time.Time) error {
	if !k.due(now) {
		return nil
	}
	owners, err := k.Store.Owners(ctx)
	if err != nil {
		return err
	}
	var unclear error
	strangers := 0
	for _, each := range owners {
		standing, err := k.People.Standing(ctx, each.Person, now)
		switch {
		case errors.Is(err, identity.ErrUnknown):
			strangers++
		case errors.Is(err, identity.ErrUnclear):
			unclear = errors.Join(unclear, err)
		case err != nil:
			return errors.Join(unclear, err)
		case standing != identity.Present && !each.Noted:
			// The 30 days begin now, not when K02 says: after a restore it can be wrong about somebody who
			// is there, and then there is time until it knows better.
			if err := k.Store.Leave(ctx, each.Person, now); err != nil {
				return errors.Join(unclear, err)
			}
		}
	}
	k.compared(now, strangers, unclear == nil)
	return unclear
}

// due reports whether the comparison has its turn: with the first night after a start, then every week, and
// every night as long as K02 does not know somebody.
func (k *Keeper) due(now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.strangers > 0 || now.Sub(k.complete) >= rhythm
}

// compared remembers what a comparison has found, and when it was complete.
func (k *Keeper) compared(at time.Time, strangers int, complete bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.strangers = strangers
	if complete {
		k.complete = at
	}
}

// unknown says in the health report that there are personal stores of people whom K02 does not know.
func (k *Keeper) unknown() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.strangers == 0 {
		return nil
	}
	return fmt.Errorf("K02 does not know %d people who have a personal store", k.strangers)
}
