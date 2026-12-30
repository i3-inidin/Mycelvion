// Package levels tells K15 which halts are in force and for how long (K15 LLD 2.1 and 3).
package levels

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Report sets the levels of all scopes before every report of the unit. A node that cannot vouch for the
// halts tells K15 nothing about them, because an old number looks like the current one.
func Report(reporter *telemetry.Reporter, state func() (halts.State, error)) {
	inForce := reporter.Gauge("halts.in-force", "{halt}", telemetry.Kind)
	age := reporter.Gauge("halts.age", "s", telemetry.Kind)
	reporter.Before(func() {
		current, err := state()
		if err != nil {
			inForce.Forget()
			age.Forget()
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
	})
}
