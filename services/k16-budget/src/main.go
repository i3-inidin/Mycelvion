// Command k16-budget: reserves, counts and limits the costs and the number of actions.
package main

import (
	"context"
	"maps"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/datarequests"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/config"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

const (
	// erasedAgain is how long after an erasure the unit looks for what calls have left that still ran
	// under the name of the person: longer than their tokens and leases last.
	erasedAgain = time.Hour
	// tidied is the time between two looks whether something has become too old.
	tidied = time.Minute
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
	people  privacy.Parts
	// erasedAgain and tidied are the constants above, except in tests.
	erasedAgain, tidied time.Duration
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
	database, err := store.Open(ctx, base, steps, "", privacy.Tables())
	if err != nil {
		return nil, err
	}
	requests := kernel.Client(privacy.Provider(chosen.PrivacyAddress))
	holds, err := privacy.NewHolds(base.Name.Component, requests)
	if err != nil {
		return nil, err
	}
	made := &parts{
		kernel: kernel, chain: kernel.Evidence(), rights: kernel.Decisions(),
		people:      privacy.Parts{Calls: requests, Database: database, Bus: bus, Own: api.Budget},
		erasedAgain: erasedAgain, tidied: tidied,
	}
	made.journal = journal.New(database, made.chain, bus, base.Log)
	facts := kernel.Client(identity.Provider(chosen.FactsAddress))
	made.ledger = postgres.NewLedger(database, api.Catalogue, postgres.Rules{
		Calendar: chosen.Calendar, Least: chosen.Least, Proving: chosen.Proving, Now: time.Now,
		Groups: identity.NewGroups(facts, api.Catalogue), Journal: made.journal, Holds: holds,
	})
	return made, nil
}

// serve answers the contract with the parts. The design of K16 names no halts: the components that ask
// it check them.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	requests, err := datarequests.Follow(base, made.people, made.ledger, made.erasedAgain)
	if err != nil {
		return nil, err
	}
	made.journal.Attach(base)
	base.Go("expired reservations and periods", made.ledger.Run(base.Log))
	base.Health.AddNotice("end of retention", made.ledger.Overdue)
	base.Go("end of retention", made.ledger.Tidy(base.Log, made.tidied))
	handlers := api.Reservations(made.ledger, made.ledger.Now)
	rules := reports.Rules{Calendar: made.ledger.Calendar, Least: made.ledger.Least}
	for _, each := range []server.Handlers{
		api.Limits(made.ledger, made.chain, made.ledger.Now),
		api.Budgets(made.ledger, made.rights, made.chain, made.ledger.Least),
		api.Definitions(made.ledger, made.rights, made.chain),
		api.Reports(made.ledger, made.rights, rules, made.ledger.Now),
		api.Exports(made.ledger, requests),
	} {
		maps.Copy(handlers, each)
	}
	return base.Serve(made.kernel.Guarded(nil, server.Provided{Contract: api.Budget, Handlers: handlers}))
}
