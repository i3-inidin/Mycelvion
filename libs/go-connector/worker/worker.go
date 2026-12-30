// Package worker makes a unit of an adapter: a connector worker that keeps K09 in step with its source and
// answers k09.connector.v1. All sources of a standard use the same program, and the installation gives each
// deployment the name that its source has as its connector.
package worker

import (
	"context"
	_ "embed" // for the contract and the errors
	"log/slog"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-connector"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/keeper"
	"github.com/i3-inidin/Mycelvion/libs/go-connector/syncs"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
)

//go:embed generated/k09.connector.v1.json
var contractText []byte

//go:embed generated/k09.errors.v1.json
var errorsText []byte

var (
	// Contract is k09.connector.v1.
	Contract = contract.MustLoad(contractText)
	// Catalogue holds the errors of K09, whose unit every connector is.
	Catalogue = problem.MustLoad("k09", errorsText)
)

// Connector describes the program for a standard.
type Connector struct {
	// Standard is its name in k09.retrieval.v1.
	Standard string
	// Workload is the name of a deployment to which the installation gives no other.
	Workload string
	Version  string
	// Open connects the source and returns its adapter. The adapter reads its own settings from the unit.
	Open func(ctx context.Context, base *unit.Base) (connector.Adapter, error)
}

// Main runs the program and returns its exit code.
func Main(described Connector, arguments []string) int {
	reader := settings.New(Catalogue.Component(), os.LookupEnv)
	workload := reader.Optional("CONNECTOR", described.Workload)
	if err := reader.Err(); err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("ended with an error", "error", err)
		return 1
	}
	return unit.Main(described.Unit(workload), arguments)
}

// Unit describes the deployment with this name.
func (c Connector) Unit(workload string) unit.Component {
	return unit.Component{Workload: workload, Version: c.Version, Catalogue: Catalogue, Build: c.build}
}

// build connects the source with K09.
func (c Connector) build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	chosen := read(base.Settings)
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	adapter, err := c.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	halts := kernel.Halts(false)
	worker := syncs.New(syncs.Settings{
		Adapter: adapter, Standard: c.Standard, Keeper: keeper.New(kernel.Client(keeper.Provider(chosen.ingest))),
		Gate: halts, Problems: Catalogue, Log: base.Log,
		Counted:  base.Telemetry.Counter("items", "{item}", telemetry.Outcome),
		Interval: chosen.interval, Complete: chosen.complete, AtATime: chosen.atATime, Largest: chosen.largest,
	})
	base.Go("syncs", func(ctx context.Context) error {
		if err := base.Ready(ctx); err != nil {
			return err
		}
		return worker.Run(ctx)
	})
	base.Health.AddNotice("source", worker.Fault)
	lag := base.Telemetry.Gauge("sync.lag", "s")
	base.Telemetry.Before(func() {
		if synced := worker.Health().Synced; !synced.IsZero() {
			lag.Set(time.Since(synced).Seconds())
		}
	})
	return base.Serve(kernel.Guarded(halts, server.Provided{
		Contract: Contract, Handlers: handlers(worker), DuringHalt: []string{"health"},
	}))
}
