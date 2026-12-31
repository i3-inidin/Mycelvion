// Package levels tells K15 which halts are in force and for how long, and what waits for a second person
// (K15 LLD 2.1 and 3).
package levels

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Report sets the levels before every report of the unit, those of the halts for all scopes. Look gives the
// book to a function if the node can vouch for it. Otherwise K15 gets nothing about halts, because an old
// number looks like the current one.
func Report(reporter *telemetry.Reporter, look func(read func(book *halts.Book)) error) {
	inForce := reporter.Gauge("halts.in-force", "{halt}", telemetry.Kind)
	age := reporter.Gauge("halts.age", "s", telemetry.Kind)
	waiting := reporter.Gauge("confirmations.waiting", "{confirmation}", telemetry.Kind)
	reporter.Before(func() {
		var current halts.State
		var second halts.Waiting
		if err := look(func(book *halts.Book) {
			current, second = book.State(wire.Now()), book.Waiting()
		}); err != nil {
			inForce.Forget()
			age.Forget()
			waiting.Forget()
			return
		}
		count, oldest := map[halts.Scope]float64{}, map[halts.Scope]time.Duration{}
		for _, halt := range current.Halts {
			count[halt.Scope]++
			oldest[halt.Scope] = max(oldest[halt.Scope], time.Since(halt.Created.Time))
		}
		for _, scope := range append(slices.Clone(halts.Orderable), halts.System) {
			inForce.Set(count[scope], string(scope))
			age.Set(oldest[scope].Seconds(), string(scope))
		}
		waiting.Set(float64(second.Halts), "halt")
		waiting.Set(float64(second.Releases), "release")
	})
}
