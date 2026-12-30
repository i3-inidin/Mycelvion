// What the unit measures for K15 about the budgets of areas (K16 LLD 3.5).

package postgres

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

// measurePause is the time between two looks at the budgets.
const measurePause = 5 * time.Second

const budgetsOfAreas = selectBudget + "WHERE scope = 'area'"

// levels has how much of the budgets of areas is used. Other budgets are not measured: who may know
// what is used of them depends on the number of people behind it.
type levels struct {
	used telemetry.Gauge
	// known are the levels that were set last, each by its area and kind.
	known map[level]bool
	last  time.Time
}

// level names a budget of an area for K15.
type level struct{ area, kind string }

// newLevels prepares the measurement.
func newLevels(reporter *telemetry.Reporter) levels {
	return levels{
		used:  reporter.Gauge("budgets.used", "1", telemetry.Area, telemetry.Kind),
		known: map[level]bool{},
	}
}

// measure looks at the budgets of all areas when the last time is long enough ago. Nothing is used of
// a budget that is gone.
func (l *Ledger) measure(ctx context.Context) error {
	if time.Since(l.levels.last) < measurePause {
		return nil
	}
	found, err := l.inPeriod(ctx, budgetsOfAreas)
	if err != nil {
		return err
	}
	before := l.levels.known
	l.levels.known, l.levels.last = make(map[level]bool, len(found)), time.Now()
	for _, state := range found {
		at := level{string(state.Area), state.Kind() + "-" + string(state.Period)}
		l.levels.used.Set(state.Share(), at.area, at.kind)
		l.levels.known[at] = true
	}
	for at := range before {
		if !l.levels.known[at] {
			l.levels.used.Set(0, at.area, at.kind)
		}
	}
	return nil
}
