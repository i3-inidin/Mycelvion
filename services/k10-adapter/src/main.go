// Command k10-adapter: carries decided calls to the providers of models and holds their credentials.
package main

import (
	"context"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/anthropic"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/bedrock"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/openai"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/outside"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/secrets"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/config"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

// bodyLimit is enough for the longest context of a model and for 256 texts to embed.
const bodyLimit = 8 << 20

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k10-adapter", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. It takes no access tokens, so it is ready without the revocations of K02.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	hosts, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, nil)
	if err != nil {
		return nil, err
	}
	credentials := secrets.New(
		kernel.Client(secrets.Provider(base.Settings.Address("K18_SECRETS_ADDRESS"))), base.Catalogue)
	if err := credentials.Follow(bus); err != nil {
		return nil, err
	}
	taken := base.Telemetry.Timer("providers.duration", telemetry.Provider, telemetry.Operation, telemetry.Code)
	caller := &calls.Caller{
		Families: map[string]calls.Family{
			"openai-compatible": openai.Compatible, "mistral": openai.Mistral,
			"anthropic": anthropic.Family{}, "bedrock": bedrock.Family{},
		},
		Ways:        outside.New(hosts, base.Identity, base.Catalogue),
		Credentials: credentials,
		Catalogue:   base.Catalogue,
		Observe: func(provider, operation, code string, took time.Duration) {
			taken.Record(took, provider, operation, code)
		},
	}
	halts := kernel.Halts(false)
	return base.Serve(server.Settings{
		Provided:  []server.Provided{{Contract: api.Provider, Handlers: api.Calls(caller, halts)}},
		Gate:      halts,
		Recorder:  kernel.Evidence(),
		BodyLimit: bodyLimit,
		// Every stream holds one of the places for calls, so there is always room for it here.
		Streams: 2 * api.CallsAtATime,
	})
}
