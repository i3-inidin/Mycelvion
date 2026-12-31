// Taking a declaration back (K11 LLD 3.4).

package declaration

import (
	"context"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// withdrawable are the states in which there is still something to take back.
var withdrawable = []State{Open, Allowed, Referred, Confirmed}

// Withdraw takes a declaration back for one of those it belongs to. Its action token ends first, so that
// nobody can execute it any more once the answer is there. Twice is the same as once. The attempt of the
// plan step goes on.
func (d *Desk) Withdraw(ctx context.Context, id wire.ID, token *callctx.Token) error {
	found, err := d.Find(ctx, id, token)
	switch {
	case err != nil:
		return err
	case found.State == Withdrawn:
		return nil
	case found.beingDecided(d.Now()):
		return ErrBusy
	case !slices.Contains(withdrawable, found.State):
		return fmt.Errorf("%w: it is %s", ErrState, found.State)
	}
	if found.State == Allowed {
		used, err := d.Tokens.Revoke(ctx, found.Token.ID)
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("%w: its action token has been used", ErrState)
		}
	}
	if err := d.Records.Withdraw(ctx, found); err != nil {
		return err
	}
	if found.Reservation != "" {
		d.Limits.Release(ctx, found.Reservation)
	}
	return nil
}
