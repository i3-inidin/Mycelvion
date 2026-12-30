// Package incidents hears from K21 which agents have to be tested again (K04 LLD 3.2; contract
// k21.report.v1).
package incidents

import (
	"context"
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Subject is the subject of k21.report.v1 with everything that happens to incidents.
const Subject = "mycelvion.k21.incidents"

// What K21 asks K04 for: the consequence of an incident that is not in force yet.
const (
	consequence = "k21.incident.consequence"
	revalidate  = "revalidate"
	requested   = "requested"
)

//go:embed generated/k21.report.v1.json
var contractText []byte

// Contract is the contract of the events of K21.
var Contract = contract.MustLoad(contractText)

// Follow has an agent blocked when K21 asks for its revalidation. One instance of the unit gets an event,
// and it comes again until the block is written down.
func Follow(bus *events.Bus, block func(ctx context.Context, entry, incident wire.ID) error) error {
	return bus.Follow(Contract, Subject, func(ctx context.Context, event events.Event) error {
		if event.Type != consequence {
			return nil
		}
		var asked struct {
			Consequence string  `json:"consequence"`
			State       string  `json:"state"`
			Incident    wire.ID `json:"incident"`
			Entry       wire.ID `json:"entry"`
		}
		if err := event.Decode(&asked); err != nil {
			return err
		}
		if asked.Consequence != revalidate || asked.State != requested {
			return nil
		}
		return block(ctx, asked.Entry, asked.Incident)
	})
}
