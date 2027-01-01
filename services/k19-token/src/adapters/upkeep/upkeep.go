// Package upkeep is what K19 does without being asked: at every start it compares its ledger with the
// evidence chain (K19 LLD 6), and from then on it deletes what is over (7).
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

// Ledger deletes what is over; postgres.Ledger does.
type Ledger interface {
	Clean(ctx context.Context) error
}

// Upkeep works beside the server of the unit.
type Upkeep struct {
	// Pause is the time between two tries to compare the ledger, and Interval that between two cleanings.
	Pause, Interval time.Duration

	keeper Keeper
	ledger Ledger
	log    *slog.Logger
}

// New returns the upkeep of a ledger.
func New(keeper Keeper, kept Ledger, log *slog.Logger) *Upkeep {
	return &Upkeep{Pause: 2 * time.Second, Interval: 10 * time.Minute, keeper: keeper, ledger: kept, log: log}
}

// Run compares the ledger until it has succeeded once, because no operation answers before that. Then it
// cleans up from time to time, until the unit ends.
func (u *Upkeep) Run(ctx context.Context) error {
	for !u.compare(ctx) {
		if !pause(ctx, u.Pause) {
			return nil
		}
	}
	for pause(ctx, u.Interval) {
		if err := u.ledger.Clean(ctx); err != nil {
			u.log.Warn("old tokens cannot be deleted, the next try is in some minutes", "error", err)
		}
	}
	return nil
}

// pause waits. It reports false when the unit ends before that.
func pause(ctx context.Context, span time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(span):
		return true
	}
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
		u.log.Warn("a new epoch has begun: the ledger was new, or the ledger or the evidence chain has lost something")
	}
	return true
}
