// What K04 says about admissions (K08 LLD 6; contract k04.events.v1).

package registry

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
)

// Admissions is the subject of k04.events.v1 with the changes of admissions, and changed the type of its events.
const (
	Admissions = "mycelvion.k04.admissions"
	changed    = "k04.admission.changed"
)

//go:embed generated/k04.events.v1.json
var eventsText []byte

// Events is the contract of the events of K04.
var Events = contract.MustLoad(eventsText)

// Follow hands on every change of an admission. One instance of the unit gets it, and it comes again until it is
// kept.
func Follow(bus *events.Bus, keep func(ctx context.Context, now revalidations.Admission) error) error {
	return bus.Follow(Events, Admissions, func(ctx context.Context, event events.Event) error {
		if event.Type != changed {
			return nil
		}
		var now revalidations.Admission
		if err := event.Decode(&now); err != nil {
			return err
		}
		return keep(ctx, now)
	})
}
