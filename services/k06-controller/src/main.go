// Command k06-controller: starts, limits and ends the sessions of agents and their triggers.
package main

import (
	"context"
	"maps"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-features"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/schedule"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/api"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/config"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/upkeep"
)

const (
	// own is the purpose of what the unit does for sessions without being asked.
	own = "system.agent-sessions"
	// watched and tidied are the times between two looks at what has to end, and at what is too old. A halt
	// has five seconds to end a session (K06 LLD 6).
	watched = time.Second
	tidied  = time.Minute
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	// Which runtime makes the sandboxes is not decided yet, so there is none (K06 LLD 1.1).
	return componentWith(nil)
}

// componentWith describes the unit with a runtime for sandboxes.
func componentWith(rooms sandbox.Runtime) unit.Component {
	return unit.Component{
		Workload: "k06", Version: version, Catalogue: api.Catalogue,
		Build: func(ctx context.Context, base *unit.Base) (unit.Handler, error) { return build(ctx, base, rooms) },
	}
}

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base, rooms sandbox.Runtime) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	switches, err := features.Connect(base, bus)
	if err != nil {
		return nil, err
	}
	front, err := switches.Guard("front.agents")
	if err != nil {
		return nil, err
	}
	sessions, proofs, err := keep(ctx, base, kernel)
	if err != nil {
		return nil, err
	}
	halts := kernel.Halts(false)
	look(base, &upkeep.Keeper{Sessions: sessions, Halts: halts, Rooms: rooms, Now: time.Now})
	handlers := api.Sessions(front)
	maps.Copy(handlers, api.Tests(&cases.Desk{
		Sessions: sessions, Rooms: rooms, Proofs: proofs, Limits: config.Tests(base.Settings), Now: time.Now,
	}))
	return base.Serve(kernel.Guarded(halts,
		server.Provided{Contract: api.Runtime, Handlers: handlers, DuringHalt: api.DuringHalt},
	))
}

// keep returns the sessions in the database of the unit, and what proves them.
func keep(ctx context.Context, base *unit.Base, kernel *trust.Kernel) (*postgres.Sessions, *journal.Journal, error) {
	steps, err := postgres.Migrations()
	if err != nil {
		return nil, nil, err
	}
	database, err := store.Open(ctx, base, steps, "halted.provider")
	if err != nil {
		return nil, nil, err
	}
	proofs := journal.New(database, kernel.Evidence(), base.Log)
	proofs.Attach(base)
	return postgres.NewSessions(database, kernel.Keys(false).Box("k06.data"), proofs), proofs, nil
}

// open is a gate that no halt closes: what the unit does by itself only ends something.
type open struct{}

// Check implements server.Gate.
func (open) Check(callctx.Call) *problem.Problem { return nil }

// look lets the unit look after its sessions.
func look(base *unit.Base, keeper *upkeep.Keeper) {
	base.Health.AddNotice("ends of sessions", keeper.Waiting)
	planned := schedule.New(base, open{})
	planned.Repeat(schedule.Work{Name: "ends of sessions", Purpose: own, Do: keeper.Watch}, watched)
	planned.Repeat(schedule.Work{Name: "remains of sessions", Purpose: own, Do: keeper.Close}, watched)
	planned.Repeat(schedule.Work{Name: "old sessions", Purpose: own, Do: keeper.Tidy}, tidied)
}
