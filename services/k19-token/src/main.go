// Command k19-token: issues the single-use token without which no tool acts.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/chain"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/upkeep"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/api"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k19", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts is what the unit consists of.
type parts struct {
	kernel  *trust.Kernel
	journal *journal.Journal
	ledger  *postgres.Ledger
	keeper  *epochs.Keeper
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
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	steps, err := postgres.Migrations()
	if err != nil {
		return nil, err
	}
	database, err := store.Open(ctx, base, steps, "halted.provider")
	if err != nil {
		return nil, err
	}
	made := &parts{kernel: kernel, journal: journal.New(database, kernel.Evidence(), bus, base.Log)}
	made.ledger = postgres.NewLedger(database, made.journal)
	made.keeper = epochs.NewKeeper(made.ledger, chain.New(kernel.Written()), made.ledger.Now)
	return made, nil
}

// serve answers the contract with the parts. An operation without a handler answers that it is not
// built yet. A halt in observation stops K19 too (K14 LLD 3.4).
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	made.journal.Attach(base)
	base.Health.Add("ledger", made.keeper.Current)
	base.Go("upkeep of the ledger", upkeep.New(made.keeper, base.Log).Run)
	handlers := api.Stopping(made.ledger, made.ledger.Now)
	return base.Serve(made.kernel.Guarded(made.kernel.Halts(true), server.Provided{
		Contract: api.ActionToken, Handlers: api.Compared(made.keeper.Current, handlers), DuringHalt: api.DuringHalt,
	}))
}
