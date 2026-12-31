// Command k13-acceptor takes the entries of the evidence chain and confirms each one when it is
// durable (K13 LLD 1 and 3).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"k8s.io/klog/v2"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/index"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/signed"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/vault"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/api"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/config"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/heartbeat"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
)

const (
	workload = "k13"
	// epoch is the epoch of the log. Starting another one is not built yet (K13 LLD 6.1).
	epoch = 1
	// bodyLimit leaves room for 500 entries of 8 KB; the LLD expects about 1 KB each.
	bodyLimit = 4 << 20
)

// version is set when the image is built.
var version = "development"

func main() {
	// Tessera writes its messages with klog; they join the log of the unit.
	klog.SetSlogLogger(slog.New(slog.NewJSONHandler(os.Stdout, nil)).
		With("component", workload, "version", version, "origin", "tessera"))
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: workload, Version: version, Catalogue: api.Catalogue, Build: build}
}

// build opens index and log and lets the chain write to them as long as the unit runs, while the
// heartbeat tells K14 how it is doing.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	verifier, decisions := kernel.Verifier(), kernel.Decisions()
	keys, settings := kernel.Keys(false), config.Read(base.Settings)
	provider := signed.Provider(settings.CheckpointAddress)
	checkpoints := client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, nil)
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	entries, err := index.Open(ctx, base, epoch)
	if err != nil {
		return nil, err
	}
	log, err := openLog(ctx, base, settings.LogDirectory)
	if err != nil {
		return nil, err
	}
	evidence := chain.New(epoch, chain.Ports{
		Index: entries, Tree: log, Keys: vault.New(keys),
		Checkpoints: signed.New(base.Name.Installation, checkpoints, keys),
	}, base.Log)
	base.Go("chain", func(ctx context.Context) error { return errors.Join(evidence.Run(ctx), log.Close()) })
	base.Go("patrol", evidence.Patrol)
	base.Health.Add("chain", evidence.Ready)
	base.Health.AddNotice("patrol", evidence.Fault)
	base.Go("heartbeat", heartbeat.New(evidence, sender(bus), base.Log).Run)
	answers := api.New(base.Name, epoch, intake.NewRules(api.Types), evidence, decisions)
	return base.Serve(server.Settings{
		Provided: []server.Provided{answers.Provided()}, Verifier: verifier, Recorder: answers, BodyLimit: bodyLimit,
	})
}

// sender returns how the heartbeat gets to K14: as an event, each with an identifier of its own.
func sender(bus *events.Bus) heartbeat.Publish {
	return func(ctx context.Context, kind string, data any) error {
		event, err := bus.New(wire.NewID(), kind, data)
		if err != nil {
			return err
		}
		return bus.Publish(ctx, event)
	}
}

// openLog opens the log. While the process before this one still has it, the unit waits; every other
// fault ends the start, because it does not pass by itself.
func openLog(ctx context.Context, base *unit.Base, directory string) (*tree.Tree, error) {
	var opened *tree.Tree
	err := base.Await(ctx, "log", func(context.Context) error {
		found, err := tree.Open(directory, epoch)
		if errors.Is(err, tree.ErrInUse) {
			return base.Catalogue.New("halted.log", problem.WithCause(err))
		}
		opened = found
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("open the log: %w", err)
	}
	return opened, nil
}
