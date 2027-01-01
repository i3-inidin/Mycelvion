// Command k11-action: takes every action from its declaration through decision and approval to its receipt.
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
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/guardians"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/proofs"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tokens"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/upkeep"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/config"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

const (
	// keptWith is the purpose of K18 under which the unit encrypts what it keeps (K11 LLD 6.2).
	keptWith = "k11.data"
	// bodyLimit is the longest request, e.g. a file with its content.
	bodyLimit = 8 << 20
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k11", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts are what the operations of the unit work with.
type parts struct {
	desk    *declaration.Desk
	library *rulebook.Library
}

// build connects the unit.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	made, err := open(ctx, base, kernel)
	if err != nil {
		return nil, err
	}
	return serve(base, kernel, made)
}

// open connects the parts with everybody whom they ask. Errors in the settings are found before the unit waits
// for its database, and then for its rules to be in force.
func open(ctx context.Context, base *unit.Base, kernel *trust.Kernel) (*parts, error) {
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	product, err := rulebook.NewProduct()
	if err != nil {
		return nil, err
	}
	keys, chain := kernel.Keys(false), kernel.Evidence()
	limits := budget.New(
		kernel.Client(budget.Provider(base.Settings.Address("K16_ADDRESS"))), base.Catalogue, base.Log)
	desk := &declaration.Desk{
		Types: actiontype.Product(), Catalogues: kernel.Catalogues(), Rights: kernel.Decisions(), Books: product,
		Limits: limits, Proofs: proofs.New(chain), Log: base.Log, Now: time.Now,
		Tokens: tokens.New(
			kernel.Client(tokens.Provider(base.Settings.Address("K19_ADDRESS"))), keys, base.Catalogue),
	}
	tools := registry.New(kernel.Client(registry.Provider(base.Settings.Address("K04_ADDRESS"))), base.Catalogue)
	if err := tools.Watch(bus); err != nil {
		return nil, err
	}
	desk.Tools = tools
	if desk.Installation, err = config.Read(base.Settings); err != nil {
		return nil, err
	}
	desk.Detector = detect.New(desk.Installation.Domains)
	records, err := keep(ctx, base, keys.Box(keptWith),
		journal.Others{Bus: bus, Chain: chain, Limits: limits, Notes: postgres.Notes{}})
	if err != nil {
		return nil, err
	}
	desk.Records = records
	if err := guardians.Follow(bus, postgres.NewExecutions(records), base.Log); err != nil {
		return nil, err
	}
	library := &rulebook.Library{
		Product: product.Rules, Shelf: postgres.NewRules(records), Rights: kernel.Decisions(),
		Signer: keys.DualSigner(rulebook.SignedFor), Now: time.Now,
	}
	return &parts{desk, library}, base.Await(ctx, "rules in force", library.Adopt)
}

// keep opens the database of the unit, and does there what no call asks for.
func keep(
	ctx context.Context, base *unit.Base, box postgres.Box, others journal.Others,
) (*postgres.Records, error) {
	steps, err := postgres.Migrations()
	if err != nil {
		return nil, err
	}
	database, err := store.Open(ctx, base, steps, "")
	if err != nil {
		return nil, err
	}
	told := journal.New(database, others, base.Log)
	told.Attach(base)
	records := postgres.NewRecords(database, box, told)
	upkeep.Attach(base, records)
	return records, nil
}

// serve answers the contract. An operation without a handler answers that it is not built yet.
func serve(base *unit.Base, kernel *trust.Kernel, made *parts) (unit.Handler, error) {
	// A halt in observation stops actions too (K14 LLD 3.4).
	halts := kernel.Halts(true)
	handlers := api.Declarations(made.desk, halts)
	maps.Copy(handlers, api.Rules(made.library))
	maps.Copy(handlers, api.Previews(made.desk, made.library, halts))
	settings := kernel.Guarded(halts, server.Provided{Contract: api.Action, Handlers: handlers})
	settings.BodyLimit = bodyLimit
	return base.Serve(settings)
}
