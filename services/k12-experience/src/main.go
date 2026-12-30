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
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/personal"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/pseudonyms"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/api"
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

// parts is what the unit consists of.
type parts struct {
	kernel *trust.Kernel
	chain  *evidence.Writer
	keys   *keys.Service
	box    *keys.Box
	hashes *pseudonyms.Hashes
	store  *postgres.Store
	// now is the clock: time.Now outside of tests.
	now func() time.Time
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
	if _, err := events.Connect(base, api.Events); err != nil {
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
		kernel: kernel, chain: kernel.Evidence(), keys: kernel.Keys(true),
		store: postgres.New(database), now: time.Now,
	}
	made.box = made.keys.Box("k12.data")
	made.hashes = pseudonyms.New(made.box, made.store, base.Log)
	return made, nil
}

// serve answers the contract with the parts. An operation without a handler answers that it is not
// built yet. The design of K12 names no halts: the components that ask it check them.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	base.Go("hash keys", made.hashes.Run)
	base.Health.AddNotice("hash keys", made.hashes.Confirmed)
	handlers := api.Runs(api.Recorder{
		Hashes: made.hashes, Records: made.store, Seals: made.box, Proofs: made.chain, Now: made.now,
	})
	maps.Copy(handlers, api.Personal(api.Memory{
		Rights: made.kernel.Decisions(), Stores: personal.New(made.keys, made.store, made.now),
	}))
	return base.Serve(made.kernel.Guarded(nil, server.Provided{Contract: api.Experience, Handlers: handlers}))
}
