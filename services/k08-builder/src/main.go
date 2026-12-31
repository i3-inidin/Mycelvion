// Command k08-builder is K08: people build agents with it, and it tests them before they become a version in
// the registry (K08 LLD).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/incidents"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/judge"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/runtime"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/api"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/config"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// The number of tests that may be at K06 at the same time: without a setting, and at most.
const (
	testsAtOnce = 4
	maxAtOnce   = 100
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k08", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet. K08 does not check
// halts: what a test does goes through K06, which stops with every other work of agents.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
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
	verdicts := journal.New(database, kernel.Evidence(), bus, base.Log)
	verdicts.Attach(base)
	atOnce := base.Settings.Number("TESTS_AT_ONCE", testsAtOnce, 1, maxAtOnce)
	records := postgres.New(database, base.Catalogue, verdicts, atOnce)
	records.Measure()
	judges, err := config.Judges(base.Settings)
	if err != nil {
		return nil, err
	}
	agents := registry.New(kernel.Client(registry.Provider(base.Settings.Address("K04_ADDRESS"))))
	with := runs.Neighbours{
		Runtime:  runtime.New(kernel.Client(runtime.Provider(base.Settings.Address("K06_ADDRESS")))),
		Judges:   judge.New(kernel.Client(judge.Provider(base.Settings.Address("K10_ADDRESS")))),
		Registry: agents,
	}
	attach(base, runs.NewRunner(records, with, base.Catalogue, base.Log, atOnce))
	gate := entries.NewGate(agents, access.New(kernel.Decisions()))
	made := drafts.NewDrafts(gate, agents, records)
	tests := runs.New(made, gate, records, with, judges)
	reports := incidents.New(kernel.Client(incidents.Provider(base.Settings.Address("K21_ADDRESS"))))
	again := revalidations.New(gate, records, reports, tests, base.Log)
	if err := registry.Follow(bus, again.Changed); err != nil {
		return nil, err
	}
	rules := api.Rules{
		Drafts: made, Runs: tests, Simulator: runs.NewSimulator(records, records), Revalidations: again,
	}
	settings := kernel.Guarded(nil)
	settings.Provided = []server.Provided{{
		Contract: api.Builder, Handlers: api.New(rules, records, current(settings)).Handlers(),
	}}
	return base.Serve(settings)
}

// current returns a check whether the unit has a list of what K02 has cut off that still counts.
func current(settings server.Settings) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if _, err := settings.Verifier.Cutoffs.RevokedBefore(ctx, "component", "k08"); err != nil {
			return api.Catalogue.New("halted.provider", problem.WithCause(err))
		}
		return nil
	}
}

// attach starts what the unit does for test runs without a request.
func attach(base *unit.Base, runner *runs.Runner) {
	base.Health.AddNotice("tests of agents", runner.TestsWait)
	base.Go("tests of agents", runner.Tests)
	base.Health.AddNotice("verdicts of test runs", runner.VerdictsWait)
	base.Go("verdicts of test runs", runner.Verdicts)
}
