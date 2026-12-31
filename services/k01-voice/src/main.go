// Command k01-voice: answers calls that a telephony provider hands over, as conversations with front agents.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k01-voice/src/api"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k01-voice", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet, and so does the
// place where adapters open their connections: its protocol has no operations that the server could find.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	if _, err := events.Connect(base, nil); err != nil {
		return nil, err
	}
	settings := kernel.Guarded(kernel.Halts(false),
		server.Provided{Contract: api.VoiceLines},
		server.Provided{Contract: api.Voice},
	)
	settings.Unknown = "unavailable.not_built"
	return base.Serve(settings)
}
