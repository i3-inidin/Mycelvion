// Command k15-quality-runner asks the assistant the questions of the test sets and says how good its
// answers are.
package main

import (
	"context"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/assistant"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/levels"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/adapters/proofs"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/api"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/config"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

// version is set when the image is built. All units of a platform have the same one, so it is also the
// version of the platform that answers the questions.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k15", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts is what the unit consists of.
type parts struct {
	kernel   *trust.Kernel
	settings running.Settings
	records  *postgres.Records
	chain    *proofs.Chain
	rights   api.Rights
	// tokens returns those with which a test person asks.
	tokens func(person string) client.Tokens
}

// build connects the unit.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	made, err := connect(ctx, base)
	if err != nil {
		return nil, err
	}
	return serve(base, made)
}

// connect builds the parts from the settings of the unit.
func connect(ctx context.Context, base *unit.Base) (*parts, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	chosen, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	told := journal.New(database, bus, base.Log)
	told.Attach(base)
	nobody := assistant.Nobody{Catalogue: base.Catalogue}
	return &parts{
		kernel: kernel,
		settings: running.Settings{
			Sets: chosen.Sets, Launched: chosen.Launched,
			Schedule: running.Schedule{Nightly: chosen.Nightly, Platform: version, Begun: time.Now()},
		},
		records: postgres.New(database, told, base.Catalogue),
		rights:  kernel.Decisions(),
		chain: proofs.New(base.Name.Installation, proofs.Sources{
			Checkpoints: own(base, proofs.Checkpoints(base.Settings.Address("K13_CHECKPOINT_ADDRESS"))),
			Entries:     own(base, proofs.Entries(base.Settings.Address("K13_ADDRESS"))),
			Keys:        kernel.Keys(false),
		}, proofs.Usual, base.Catalogue),
		tokens: func(string) client.Tokens { return nobody },
	}, nil
}

// own returns a client for calls on the unit's own account, which need no token.
func own(base *unit.Base, provider client.Provider) *client.Client {
	return client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, nil)
}

// serve starts the runs and answers the contract.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	k05 := assistant.Provider(base.Settings.Address("K05_ADDRESS"))
	transport := base.Identity.Transport(k05.Workload)
	as := func(person string) *client.Client {
		return client.New(k05, transport, base.Catalogue, made.tokens(person))
	}
	runner := running.New(made.settings, running.Parts{
		Assistant: assistant.New(as, base.Log), Chain: made.chain, Records: made.records,
		Catalogue: base.Catalogue, Log: base.Log,
	})
	base.Go("quality runs", runner.Work)
	standing := levels.New(base.Telemetry, made.records, made.settings, base.Log)
	base.Go("levels of the pilot targets", standing.Work)
	answers := api.New(made.records, runner, made.rights, made.settings)
	return base.Serve(made.kernel.Guarded(made.kernel.Halts(false),
		server.Provided{Contract: api.Quality, Handlers: answers.Handlers()}))
}
