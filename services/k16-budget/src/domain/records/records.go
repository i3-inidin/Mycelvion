// Package records says what is kept about the calls of a person, and for how long (K16 LLD 2 and 4.3).
package records

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// Page is how many records of a person K17 gets at a time.
const Page = 1000

const (
	// reservationDays is for how many days a reservation is kept after its end.
	reservationDays = 7
	// counterDays is for how many days a counter is kept after its period: longer than any reservation
	// that holds something in it, because the commit of an expired one still counts there.
	counterDays = 8
	// margin is how much longer everything is kept. A report that begins on the oldest day of usage has
	// so much time to be computed before that day is gone.
	margin = time.Hour
)

// Record is what is kept about a committed call.
type Record struct {
	ID    wire.ID
	At    time.Time
	Costs budgets.Attribution
	Task  string
	Model string
	Cost  money.Amount
	Usage reservations.Tokens
	Run   wire.ID
}

// Limits are the moments before which something is too old to be kept.
type Limits struct {
	// Usage is compared with the time of a call, Reservations with their end, and Counters with the end
	// of their period.
	Usage, Reservations, Counters time.Time
}

// LimitsAt returns the limits at a moment. They move once a day, an hour after it has begun, so that
// K17 is not asked about the same person all day long.
func LimitsAt(calendar periods.Calendar, moment time.Time) Limits {
	moment = moment.Add(-margin)
	return Limits{
		Usage:        reports.Rules{Calendar: calendar}.Since(moment),
		Reservations: calendar.Back(moment, 0, reservationDays),
		Counters:     calendar.Back(moment, 0, counterDays),
	}
}
