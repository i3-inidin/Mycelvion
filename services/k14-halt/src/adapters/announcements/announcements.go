// Package announcements publishes what happens to halts, for components that have to do something once
// because of it (K14 LLD 3.6, contract k14.events.v1).
package announcements

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

//go:embed generated/k14.events.v1.json
var contractText []byte

// Contract is k14.events.v1.
var Contract = contract.MustLoad(contractText)

// Subject is where the events are published.
const Subject = "mycelvion.k14.halts"

// At returns how events get to a transport. An event has the time of its change, however late it comes.
func At(bus *events.Bus) deliver.Announce {
	return func(ctx context.Context, change halts.Event) error {
		event, err := bus.New(change.ID, change.Kind, change.Data)
		if err != nil {
			return err
		}
		event.Time = change.At
		return bus.Publish(ctx, event)
	}
}
