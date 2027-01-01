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
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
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

// build lets the chain write as long as the unit runs, while the heartbeat tells K14 how it is doing.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	verifier, decisions, rules := kernel.Verifier(), kernel.Decisions(), intake.NewRules(api.Types, api.Released)
	settings, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	evidence, err := open(ctx, base, settings, kernel.Keys(false), rules)
	if err != nil {
		return nil, err
	}
	base.Go("patrol", evidence.Patrol)
	base.Go("heartbeat", heartbeat.New(evidence, sender(bus), base.Log).Run)
	base.Health.Add("chain", evidence.Ready)
	base.Health.AddNotice("patrol", evidence.Fault)
	base.Health.AddNotice("epoch", evidence.Confirmed)
	answers := api.New(base.Name, rules, evidence, decisions)
	return base.Serve(server.Settings{
		Provided: []server.Provided{answers.Provided()}, Verifier: verifier, Recorder: answers, BodyLimit: bodyLimit,
	})
}

// open opens index and log, and runs the chain over them.
func open(
	ctx context.Context, base *unit.Base, settings config.Settings, service *keys.Service, rules *intake.Rules,
) (*chain.Chain, error) {
	entries, err := index.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	volume, log, err := openLog(ctx, base, settings.LogDirectory)
	if err != nil {
		return nil, err
	}
	provider := signed.Provider(settings.CheckpointAddress)
	calls := client.New(provider, base.Identity.Transport(provider.Workload), base.Catalogue, nil)
	evidence := chain.New(log.Epoch(), chain.Ports{
		Installation: base.Name.Installation, Index: entries.Epoch(log.Epoch()), Tree: log,
		Archive: archive{entries, volume}, Keys: vault.New(service),
		Checkpoints: signed.New(base.Name.Installation, calls, service),
		Draft: func(kind string, fields any) (intake.Draft, error) {
			return rules.Own(base.Name, kind, fields)
		},
	}, settings.NewEpoch, base.Log)
	base.Go("chain", func(ctx context.Context) error {
		return errors.Join(evidence.Run(ctx), volume.Close())
	})
	return evidence, nil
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

// openLog opens the volume and the log of the last epoch in it. While the process before this one still has
// the volume, the unit waits; every other fault ends the start, because it does not pass by itself.
func openLog(ctx context.Context, base *unit.Base, directory string) (*tree.Volume, *tree.Tree, error) {
	var volume *tree.Volume
	err := base.Await(ctx, "log", func(context.Context) error {
		mounted, err := tree.Mount(directory)
		if errors.Is(err, tree.ErrInUse) {
			return base.Catalogue.New("halted.log", problem.WithCause(err))
		}
		volume = mounted
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("open the log: %w", err)
	}
	log, err := volume.Latest(ctx)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("open the log: %w", err), volume.Close())
	}
	return volume, log, nil
}

// archive has the stores of all epochs: rows in the database and files on the volume.
type archive struct {
	entries *index.Database
	volume  *tree.Volume
}

// Ended implements chain.Archive.
func (a archive) Ended(number, size uint64, root wire.Hash) (chain.Index, chain.Record, error) {
	log, err := a.volume.Ended(number, size, root)
	if err != nil {
		return nil, nil, err
	}
	return a.entries.Epoch(number), log, nil
}

// Begin implements chain.Archive.
func (a archive) Begin(number uint64) (chain.Index, chain.Tree, error) {
	log, err := a.volume.Open(number)
	if err != nil {
		return nil, nil, err
	}
	return a.entries.Epoch(number), log, nil
}
