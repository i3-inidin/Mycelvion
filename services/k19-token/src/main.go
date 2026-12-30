// Command k19-token: issues the single-use token without which no tool acts.
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/chain"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/signing"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/upkeep"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/api"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/consuming"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/issuing"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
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
	bus     *events.Bus
	halts   *halt.Follower
	proofs  *evidence.Writer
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
	// A halt in observation stops K19 too (K14 LLD 3.4).
	made := &parts{kernel: kernel, bus: bus, halts: kernel.Halts(true), proofs: kernel.Evidence()}
	made.journal = journal.New(database, made.proofs, bus, base.Log)
	made.ledger = postgres.NewLedger(database, made.journal)
	made.keeper = epochs.NewKeeper(made.ledger, chain.New(kernel.Written()), made.ledger.Now)
	return made, nil
}

// serve answers the contract with the parts.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	made.journal.Attach(base)
	base.Health.Add("ledger", made.keeper.Current)
	base.Go("upkeep of the ledger", upkeep.New(made.keeper, made.ledger, base.Log).Run)
	if err := announcements.New(made.ledger, made.keeper).Attach(made.bus); err != nil {
		return nil, err
	}
	handlers := api.Stopping(made.ledger, made.ledger.Now)
	maps.Copy(handlers, api.Issuing(issuer(base, made)))
	maps.Copy(handlers, api.Consuming(&consuming.Consumer{
		Halts: made.halts, Ledger: made.ledger, Journal: made.journal, Proofs: made.proofs,
	}, made.ledger.Now))
	return base.Serve(made.kernel.Guarded(made.halts, server.Provided{
		Contract: api.ActionToken, Handlers: api.Compared(made.keeper.Current, handlers), DuringHalt: api.DuringHalt,
	}))
}

// issuer connects the use case with everybody who has to agree to a token.
func issuer(base *unit.Base, made *parts) *issuing.Issuer {
	keys := made.kernel.Keys(false)
	reservations := made.kernel.Client(budget.Provider(base.Settings.Address("K16_ADDRESS")))
	return &issuing.Issuer{
		Name: base.Name.URI().String(), Now: made.ledger.Now,
		Keys: keys, Halts: made.halts, Rights: made.kernel.Decisions(), Reservations: budget.New(reservations),
		Ledger: made.ledger, Proofs: made.proofs, Signer: signing.New(keys.Signer(tokens.Purpose)),
	}
}
