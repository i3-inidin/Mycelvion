// Command k11-action: takes every action from its declaration through decision and approval to its receipt.
package main

import (
	"context"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/guardians"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/proofs"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/receipts"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tokens"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tools"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/upkeep"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/config"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/actiontype"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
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
	desk     *declaration.Desk
	executor *execution.Executor
	library  *rulebook.Library
	halts    *halt.Follower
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
	permits := tokens.New(
		kernel.Client(tokens.Provider(base.Settings.Address("K19_ADDRESS"))), keys, base.Catalogue)
	desk := &declaration.Desk{
		Types: actiontype.Product(), Catalogues: kernel.Catalogues(), Rights: kernel.Decisions(), Books: product,
		Limits: limits, Proofs: proofs.New(chain), Log: base.Log, Now: time.Now, Tokens: permits,
	}
	admitted := registry.New(kernel.Client(registry.Provider(base.Settings.Address("K04_ADDRESS"))), base.Catalogue)
	if err := admitted.Watch(bus); err != nil {
		return nil, err
	}
	desk.Tools = admitted
	if desk.Installation, err = config.Read(base.Settings); err != nil {
		return nil, err
	}
	adapters, err := reach(base, kernel, desk.Installation)
	if err != nil {
		return nil, err
	}
	desk.Adapters = adapters
	desk.Detector = detect.New(desk.Installation.Domains)
	records, err := keep(ctx, base, keys.Box(keptWith),
		journal.Others{Bus: bus, Chain: chain, Limits: limits, Notes: postgres.Notes{}})
	if err != nil {
		return nil, err
	}
	desk.Records = records
	// A halt in observation stops actions too (K14 LLD 3.4).
	executions, halts := postgres.NewExecutions(records), kernel.Halts(true)
	if err := guardians.Follow(bus, executions, base.Log); err != nil {
		return nil, err
	}
	executor := &execution.Executor{
		Installation: desk.Installation, Types: desk.Types, Detector: desk.Detector, Tools: admitted, Books: product,
		Halts: halts, Tokens: permits, Receipts: receipts.New(keys.DualSigner(receipts.Purpose), base.Name),
		Adapters: adapters, Decisions: proofs.New(chain), Limits: limits, Records: executions, Proofs: executions,
		Log: base.Log, Now: time.Now,
	}
	upkeep.Finish(base, executor)
	library := &rulebook.Library{
		Product: product.Rules, Shelf: postgres.NewRules(records), Rights: kernel.Decisions(),
		Signer: keys.DualSigner(rulebook.SignedFor), Now: time.Now,
	}
	return &parts{desk, executor, library, halts}, base.Await(ctx, "rules in force", library.Adopt)
}

// reach returns the adapters that the tools of the installation need. One without an address is an error at the
// start, and not with the first action that needs it.
func reach(
	base *unit.Base, kernel *trust.Kernel, connected *installation.Installation,
) (*tools.Adapters, error) {
	calls := make(map[string]*client.Client)
	for _, adapter := range connected.Adapters() {
		setting := strings.ToUpper(strings.ReplaceAll(adapter, "-", "_")) + "_ADDRESS"
		calls[adapter] = kernel.Client(tools.Provider(adapter, base.Settings.Address(setting)))
	}
	return tools.New(calls, base.Catalogue, base.Log), base.Settings.Err()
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
	handlers := api.Declarations(made.desk, made.halts)
	maps.Copy(handlers, api.Executions(made.executor))
	maps.Copy(handlers, api.Rules(made.library))
	maps.Copy(handlers, api.Previews(made.desk, made.library, made.halts))
	settings := kernel.Guarded(made.halts, server.Provided{Contract: api.Action, Handlers: handlers})
	settings.BodyLimit = bodyLimit
	return base.Serve(settings)
}
