// Command k10-gateway: sends every model call to a model that is allowed for its data class, within the budget.
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/schedule"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/carrier"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/presidio"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/config"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k10", Version: version, Catalogue: api.Catalogue, Build: build}
}

// bodyLimit is the longest request, e.g. a conversation with many passages.
const bodyLimit = 8 << 20

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	halts, decisions, chain := kernel.Halts(false), kernel.Decisions(), kernel.Evidence()
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	changes := journal.New(database, chain, bus, base.Log)
	changes.Attach(base)
	entries := postgres.NewCatalogue(database, api.Catalogue, changes)
	base.Health.AddNotice("providers", entries.Misplaced)
	engine, err := connectEngine(base, kernel, bus, decisions, chain)
	if err != nil {
		return nil, err
	}
	engine.Catalogue, engine.Steps = entries, postgres.StepTokens{Database: database}
	closeLostCalls(base, halts, lost.New(postgres.Settled{Database: database}, journal.Lost{
		Calls: journal.Calls{Chain: chain}, Written: kernel.Written(), Problems: api.Catalogue,
	}, journal.Patience))
	handlers := api.Administration(entries, decisions)
	maps.Copy(handlers, api.Models(entries, engine.Router))
	maps.Copy(handlers, api.Calls(engine, halts))
	maps.Copy(handlers, api.State(engine.Health))
	settings := kernel.Guarded(halts, server.Provided{Contract: api.Model, Handlers: handlers})
	settings.BodyLimit = bodyLimit
	return base.Serve(settings)
}

// closeLostCalls starts the search for calls to models that have no end in the evidence chain.
func closeLostCalls(base *unit.Base, gate server.Gate, finder *lost.Finder[calls.Entry]) {
	const name = "lost calls"
	counter := base.Telemetry.Counter("calls.lost", "{call}", telemetry.Provider, telemetry.Model)
	schedule.New(base, gate).Repeat(schedule.Work{
		Name: name, Purpose: "operations", Do: func(ctx context.Context) error {
			found, err := finder.Round(ctx)
			for _, each := range found.Closed {
				counter.Add(1, each.Fields.Provider, each.Fields.Model)
				base.Log.Warn("a call to a model had no end in the evidence chain", "run", each.Run)
			}
			for _, each := range found.Taken {
				base.Log.Warn("a call that seemed to have no end has one", "run", each.Run)
			}
			return err
		},
	}, finder.Pause())
	base.Health.AddNotice(name, finder.Fault)
}

// connectEngine connects the calls to models with those who have a say in them: K02, K03 and K04 in the
// choice of a model, K16 for its cost, and k10-adapter, which calls the providers.
func connectEngine(
	base *unit.Base, kernel *trust.Kernel, bus *events.Bus, decisions *decision.Client, chain *evidence.Writer,
) (*calls.Engine, error) {
	chosen, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	providers := health.NewProviders()
	breakers := journal.NewBreakers(bus, base.Log)
	providers.Changed = breakers.Changed
	base.Go("state of the providers", breakers.Run)
	admissions := registry.NewAdmissions(kernel.Client(registry.Provider(chosen.RegistryAddress)), api.Catalogue)
	if err := admissions.Watch(bus); err != nil {
		return nil, err
	}
	router := &routing.Router{
		Admissions: admissions, Rights: access.Models{Decisions: decisions},
		People: identity.NewPeople(kernel.Client(identity.Provider(chosen.FactsAddress)), api.Catalogue),
		Health: providers,
	}
	return &calls.Engine{
		Router: router, Health: providers, Problems: api.Catalogue, Chain: journal.Calls{Chain: chain},
		Masking: masking.Guard{
			Program:  presidio.Open(base, chosen.MaskingAddress, chosen.MaskingLanguages),
			Patterns: chosen.MaskingPatterns,
		},
		Budgets: budget.New(kernel.Client(budget.Provider(chosen.BudgetAddress)), base),
		Carrier: carrier.New(kernel.Client(carrier.Provider(chosen.AdapterAddress)), api.Catalogue),
	}, nil
}
