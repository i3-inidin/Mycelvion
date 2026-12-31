// Command k13-checkpoint signs the tree of the evidence chain, so that nobody can change what was in it
// without being noticed, and gets time stamps for what it has signed (K13 LLD 4).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/adapters/acceptor"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/adapters/authorities"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/adapters/register"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/adapters/vault"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/api"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/config"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

const workload = "k13-checkpoint"

// version is set when the image is built.
var version = "development"

func main() { os.Exit(unit.Main(component(), os.Args[1:])) }

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: workload, Version: version, Catalogue: api.Catalogue, Build: build}
}

// build opens the register and lets signer and stamper work as long as the unit runs. The unit is ready with
// its register alone: the acceptor asks it for the last checkpoint before it is ready itself.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	chosen, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	keys, k13 := kernel.Keys(false), evidence.Provider(base.Settings.Address("K13_ADDRESS"))
	calls := client.New(k13, base.Identity.Transport(k13.Workload), base.Catalogue, nil)
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	kept, err := register.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	signer := checkpoints.New(base.Name.Installation, checkpoints.Ports{
		Log: acceptor.New(calls), Register: kept, Keys: vault.New(keys), Publish: sender(bus),
	}, chosen.Known, base.Log)
	stamper := stamps.New(chosen.Stamps.Interval, stamps.Ports{
		Register: kept.Stamps(), Publish: sender(bus),
		Authority: authorities.New(chosen.Stamps.Authorities, chosen.Stamps.Trusted),
	}, base.Log)
	writer := evidence.NewWriter(workload, calls, base.Catalogue)
	entries := kept.Stamps().Relay(base.Log, acceptor.Record(writer))
	base.Go("checkpoints", signer.Run)
	base.Go("time stamps", stamper.Run)
	base.Go("entries", entries.Run)
	base.Health.AddNotice("checkpoints", signer.Fault)
	base.Health.AddNotice("time stamps", stamper.Fault)
	base.Health.AddNotice("entries", entries.Waiting)
	parts := api.Parts{Signer: signer, Checkpoints: kept, Stamper: stamper, Stamps: kept.Stamps()}
	return base.Serve(server.Settings{Provided: []server.Provided{api.New(parts).Provided()}, Recorder: writer})
}

// sender returns how signer and stamper get heard: with events, each with an identifier of its own.
func sender(bus *events.Bus) checkpoints.Publish {
	return func(ctx context.Context, kind string, data any) error {
		event, err := bus.New(wire.NewID(), kind, data)
		if err != nil {
			return err
		}
		return bus.Publish(ctx, event)
	}
}
