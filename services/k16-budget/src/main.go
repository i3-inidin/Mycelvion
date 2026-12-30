// Command k16-budget: reserves, counts and limits the costs and the number of actions.
package main

import (
	"context"
	"maps"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/config"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k16", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts is what the unit consists of.
type parts struct {
	kernel  *trust.Kernel
	chain   *evidence.Writer
	rights  *decision.Client
	journal *journal.Journal
	ledger  *postgres.Ledger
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
	steps, err := postgres.Migrations()
	if err != nil {
		return nil, err
	}
	database, err := store.Open(ctx, base, steps, "")
	if err != nil {
		return nil, err
	}
	made := &parts{kernel: kernel, chain: kernel.Evidence(), rights: kernel.Decisions()}
	made.journal = journal.New(database, made.chain, bus, base.Log)
	facts := kernel.Client(identity.Provider(chosen.FactsAddress))
	made.ledger = postgres.NewLedger(database, api.Catalogue, postgres.Rules{
		Calendar: chosen.Calendar, Least: chosen.Least, Proving: chosen.Proving, Now: time.Now,
		Groups: identity.NewGroups(facts, api.Catalogue), Journal: made.journal,
	})
	return made, nil
}

// serve answers the contract with the parts. An operation without a handler answers that it is not
// built yet. The design of K16 names no halts: the components that ask it check them.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	made.journal.Attach(base)
	base.Go("expired reservations and periods", made.ledger.Run(base.Log))
	handlers := api.Reservations(made.ledger, made.ledger.Now)
	rules := reports.Rules{Calendar: made.ledger.Calendar, Least: made.ledger.Least}
	for _, each := range []server.Handlers{
		api.Limits(made.ledger, made.chain, made.ledger.Now),
		api.Budgets(made.ledger, made.rights, made.chain, made.ledger.Least),
		api.Definitions(made.ledger, made.rights, made.chain),
		api.Reports(made.ledger, made.rights, rules, made.ledger.Now),
	} {
		maps.Copy(handlers, each)
	}
	return base.Serve(made.kernel.Guarded(nil, server.Provided{Contract: api.Budget, Handlers: handlers}))
}
