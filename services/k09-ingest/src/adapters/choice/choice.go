// Package choice hears when K10 may answer otherwise than when it refused vectors (K09 LLD 3.1): after a
// change of its catalogue, of the routing rules of an area, or of an admission in K04.
package choice

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// settling is how long somebody can still decide by an admission as it was before: K10 and K03 keep an
// answer of K04 for a minute at most, and it may have been on its way before. K10 reads its own catalogue
// for every call.
const settling = 65 * time.Second

//go:embed generated/k04.events.v1.json
var registryText []byte

//go:embed generated/k10.events.v1.json
var gatewayText []byte

// The contracts of the events that K09 follows here.
var (
	Registry = contract.MustLoad(registryText)
	Gateway  = contract.MustLoad(gatewayText)
)

// Subjects are those with what the choice of models depends on.
var Subjects = []transport.Follow{
	{Provider: Registry, Subject: "mycelvion.k04.admissions"},
	{Provider: Gateway, Subject: "mycelvion.k10.models"},
	{Provider: Gateway, Subject: "mycelvion.k10.providers"},
	{Provider: Gateway, Subject: "mycelvion.k10.rules"},
}

// Follow reports every change after which a model may be allowed that was not allowed before, with the time
// until everybody decides by it. One instance of the unit gets an event, and it comes again until the
// change is written down.
func Follow(bus *events.Bus, changed func(ctx context.Context, settling time.Duration) error) error {
	for _, each := range Subjects {
		err := bus.Follow(each.Provider, each.Subject, func(ctx context.Context, event events.Event) error {
			opens, settles, err := opening(event)
			if err != nil || !opens {
				return err
			}
			return changed(ctx, settles)
		})
		if err != nil {
			return fmt.Errorf("follow %s: %w", each.Subject, err)
		}
	}
	return nil
}

// opening reports whether a model may be allowed after an event that was not allowed before, and how long
// it takes until everybody decides by that.
func opening(event events.Event) (opens bool, settles time.Duration, err error) {
	var about struct {
		Kind  string `json:"kind"`
		State string `json:"state"`
	}
	if err := event.Decode(&about); err != nil {
		return false, 0, err
	}
	switch event.Type {
	case "k04.admission.changed":
		return about.Kind == "model" && about.State == "admitted", settling, nil
	case "k10.model.changed", "k10.provider.changed":
		return about.State != "withdrawn", 0, nil
	case "k10.rules.changed":
		return true, 0, nil
	}
	return false, 0, nil
}
