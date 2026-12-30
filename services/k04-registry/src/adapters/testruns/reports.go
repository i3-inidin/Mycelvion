// What K08 reports about agents that it tests again because of an incident (K04 LLD 3.2; contract
// k08.events.v1).

package testruns

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// Revalidations is the subject of k08.events.v1 with the results.
const Revalidations = "mycelvion.k08.revalidations"

// results are the types of the events and what they say.
var results = map[string]string{
	"k08.revalidation.passed": "passed",
	"k08.revalidation.failed": "failed",
}

//go:embed generated/k08.events.v1.json
var eventsText []byte

// Events is the contract of the events of K08.
var Events = contract.MustLoad(eventsText)

// Follow hands on every result. One instance of the unit gets it, and it comes again until it is kept.
func Follow(bus *events.Bus, reported func(ctx context.Context, report registry.Report) error) error {
	return bus.Follow(Events, Revalidations, func(ctx context.Context, event events.Event) error {
		result, known := results[event.Type]
		if !known {
			return nil
		}
		var found struct {
			Entry    wire.ID         `json:"entry"`
			Number   registry.Number `json:"version"`
			Incident wire.ID         `json:"incident"`
			Run      wire.ID         `json:"test_run"`
		}
		if err := event.Decode(&found); err != nil {
			return err
		}
		return reported(ctx, registry.Report{
			Entry: found.Entry, Number: found.Number, Incident: found.Incident,
			Found: registry.Retest{Run: found.Run, Result: result, Reported: event.Time},
		})
	})
}
