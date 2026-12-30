// Command k12-experience: records what runs have shown and gives back what helps with a task.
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
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/knowledge"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/personal"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/pseudonyms"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/api"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/config"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k12", Version: version, Catalogue: api.Catalogue, Build: build}
}

// pause is the time between two looks whether nightly work is due, and before it is tried again.
const pause = 10 * time.Minute

// parts is what the unit consists of.
type parts struct {
	kernel *trust.Kernel
	bus    *events.Bus
	chain  *evidence.Writer
	keys   *keys.Service
	box    *keys.Box
	hashes *pseudonyms.Hashes
	store  *postgres.Store
	// now is the clock, and pause the time between two looks at it; tests have others.
	now   func() time.Time
	pause time.Duration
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
	database, err := store.Open(ctx, base, steps, "")
	if err != nil {
		return nil, err
	}
	made := &parts{
		kernel: kernel, bus: bus, chain: kernel.Evidence(), keys: kernel.Keys(true),
		store: postgres.New(database), now: time.Now, pause: pause,
	}
	made.box = made.keys.Box("k12.data")
	made.hashes = pseudonyms.New(made.box, made.store, base.Log)
	return made, nil
}

// serve answers the contract with the parts. An operation without a handler answers that it is not
// built yet. The design of K12 names no halts: the components that ask it check them.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	settings := config.Read(base.Settings)
	base.Go("hash keys", made.hashes.Run)
	base.Health.AddNotice("hash keys", made.hashes.Confirmed)
	follower := &knowledge.Follower{
		Calls:   made.kernel.Client(knowledge.Provider(settings.Knowledge)),
		Records: made.store, Proofs: made.chain, Log: base.Log, Now: made.now, Pause: made.pause,
	}
	if err := follower.Attach(base, made.bus); err != nil {
		return nil, err
	}
	handlers := api.Runs(api.Recorder{
		Hashes: made.hashes, Records: made.store, Seals: made.box, Proofs: made.chain, Now: made.now,
	})
	rights := made.kernel.Decisions()
	maps.Copy(handlers, api.Personal(api.Memory{
		Rights: rights, Stores: personal.New(made.keys, made.store, made.now),
	}))
	maps.Copy(handlers, api.Reports(api.Reporter{Rights: rights, Counts: made.store, Least: settings.Least}))
	return base.Serve(made.kernel.Guarded(nil, server.Provided{Contract: api.Experience, Handlers: handlers}))
}
