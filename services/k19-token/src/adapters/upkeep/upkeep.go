// Package upkeep is what K19 does without being asked: at every start it compares its ledger with the
// evidence chain (K19 LLD 6).
package upkeep

import (
	"context"
	"log/slog"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// Keeper compares the ledger; epochs.Keeper does.
type Keeper interface {
	// Check reports whether a new epoch had to begin.
	Check(ctx context.Context) (begun bool, err error)
}

// Upkeep works beside the server of the unit.
type Upkeep struct {
	// Pause is the time between two tries.
	Pause time.Duration

	keeper Keeper
	log    *slog.Logger
}

// New returns the upkeep of a ledger.
func New(keeper Keeper, log *slog.Logger) *Upkeep {
	return &Upkeep{Pause: 2 * time.Second, keeper: keeper, log: log}
}

// Run compares the ledger until it has succeeded once, because no operation answers before that. Then it
// waits for the end of the unit.
func (u *Upkeep) Run(ctx context.Context) error {
	for !u.compare(ctx) {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(u.Pause):
		}
	}
	<-ctx.Done()
	return nil
}

// compare compares the ledger in a run of its own, and reports whether that has succeeded.
func (u *Upkeep) compare(ctx context.Context) bool {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(revocations.Purpose))
	defer cancel()
	begun, err := u.keeper.Check(ctx)
	if err != nil {
		u.log.Warn("the ledger cannot be compared with the evidence chain", "error", err)
		return false
	}
	if begun {
		u.log.Warn("a new epoch has begun: the ledger was new or had lost something")
	}
	return true
}
