// Command k14-halt is the kill switch. It keeps the halts the same on every node and tells every
// component what is halted (K14 LLD).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/permits"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/replica"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/api"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/config"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
)

// releasePurpose is the purpose of the keys that sign releases (K18 LLD 3).
const releasePurpose = "k14.release"

// callers is how many requests and how many streams a node takes at the same time. Every instance of
// every component has a stream, and all of them can come to one node when the others are away.
const callers = 1024

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k14", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build starts the node with the files on its volume and serves what the node knows. It does not wait
// for the other nodes: until there is a majority, the unit answers that it has none.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	settings, err := config.Read(base.Settings, base.Profile)
	if err != nil || base.Settings.Err() != nil {
		return nil, err // the unit adds what the reader has found
	}
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	node, err := replica.Open(replica.Own{Identity: base.Identity, Log: base.Log}, settings.Cluster)
	if err != nil {
		return nil, err
	}
	base.Go("node", node.Run)
	base.Health.Add("majority", node.Current)
	people := &orders.Service{
		Ledger:       node,
		Authority:    permits.Authority{Decisions: kernel.Decisions()},
		Signer:       permits.Signer{Keys: kernel.Keys(false).DualSigner(releasePurpose)},
		Installation: base.Name.Installation,
		Minutes:      settings.Minutes, InstallationMinutes: settings.InstallationMinutes,
	}
	guarded := kernel.Guarded(nil, api.New(node, people).Provided())
	guarded.InFlight, guarded.Streams = callers, callers
	return base.Serve(guarded)
}
