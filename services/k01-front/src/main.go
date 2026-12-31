// Command k01-front: lets people and agents from outside the organisation ask front agents, without an
// account and without a token of the platform.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-features"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-front/src/api"
)

// atOnce is how many calls from outside the unit answers at a time. As long as it is a hull, each of them
// costs an entry in the evidence chain and gives nobody anything.
const atOnce = 16

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k01-front", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit and opens both doors. Inside there is only its health: no other component calls
// it. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	area, err := wire.ParseArea(base.Settings.Optional("AREA", "front"))
	if err != nil {
		return nil, fmt.Errorf("the area of the front agents: %w", err)
	}
	outer, err := door.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, nil)
	if err != nil {
		return nil, err
	}
	switches, err := features.Connect(base, bus)
	if err != nil {
		return nil, err
	}
	offer, err := switches.Switch(api.Feature)
	if err != nil {
		return nil, err
	}
	inside := kernel.Guarded(kernel.Halts(false))
	outside := inside
	outside.Log, outside.InFlight, outside.Provided = outer.Log(), atOnce, api.Outside(offer, area)
	answering, err := base.Serve(outside)
	if err != nil {
		return nil, err
	}
	outer.Serve(api.Protected(answering))
	return base.Serve(inside)
}
