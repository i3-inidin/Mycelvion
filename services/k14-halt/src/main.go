// Command k14-halt is the kill switch. It keeps the halts the same on every node, tells every component
// what is halted, and halts the installation itself when the trust kernel is missing (K14 LLD).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/permits"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/replica"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/revocations"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/signals"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/api"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/config"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/watch"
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
	if err := watchers(base, kernel, node, settings); err != nil {
		return nil, err
	}
	deliveries(base, kernel, node, settings)
	people := &orders.Service{
		Ledger:       node,
		Authority:    permits.Authority{Decisions: kernel.Decisions()},
		Signer:       permits.Signer{Keys: kernel.Keys(false).DualSigner(releasePurpose)},
		Installation: base.Name.Installation,
		Revoke:       settings.ActionTokens != "",
		Minutes:      settings.Minutes, InstallationMinutes: settings.InstallationMinutes,
	}
	guarded := kernel.Guarded(nil, api.New(node, people).Provided())
	guarded.InFlight, guarded.Streams = callers, callers
	return base.Serve(guarded)
}

// deliveries lets the leader bring to others what a change of the halts means for them.
func deliveries(base *unit.Base, kernel *trust.Kernel, node *replica.Node, settings config.Settings) {
	if settings.ActionTokens == "" {
		return // nobody issues action tokens in this installation
	}
	k19 := kernel.Client(revocations.Provider(settings.ActionTokens))
	courier := deliver.NewRevocations(node, revocations.At(k19), base.Log)
	base.Go("revocations", courier.Run)
	base.Health.AddNotice("revocations", courier.Fault)
}

// watchers lets the node hear and ask K13, ask K18, and hear what K15 finds.
func watchers(base *unit.Base, kernel *trust.Kernel, node *replica.Node, settings config.Settings) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	start := func(name string, component watch.Component) *watch.Watcher {
		watcher := watch.New(component, node, settings.Minutes, base.Log)
		base.Go("watch the "+name, watcher.Run)
		base.Health.AddNotice(name, watcher.Fault) // the node itself does its work
		return watcher
	}
	k13 := kernel.Client(evidence.Provider(base.Settings.Address("K13_ADDRESS")))
	k18 := kernel.Client(keys.Provider(base.Settings.Address("K18_ADDRESS")))
	chain := start("evidence chain", watch.Evidence(settings.EvidenceSilence, signals.AskEvidence(k13)))
	start("keys", watch.Keys(settings.KeysSilence, signals.AskKeys(k18)))
	if err := signals.Hear(bus, chain); err != nil {
		return err
	}
	return signals.Follow(bus, node)
}
