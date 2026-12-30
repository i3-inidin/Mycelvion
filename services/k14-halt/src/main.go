// Command k14-halt is the kill switch. It keeps the halts the same on every node, tells every component
// what is halted, halts the installation itself when the trust kernel is missing, and brings to others
// what a halt means for them (K14 LLD).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/levels"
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
	levels.Report(base.Telemetry, node.State)
	bus, err := events.Connect(base, announcements.Contract)
	if err != nil {
		return nil, err
	}
	behind := background{
		Base: base, kernel: kernel, node: node, bus: bus, settings: settings,
		askChain: signals.AskEvidence(kernel.Client(evidence.Provider(base.Settings.Address("K13_ADDRESS")))),
		askKeys:  signals.AskKeys(kernel.Client(keys.Provider(base.Settings.Address("K18_ADDRESS")))),
	}
	behind.deliver()
	if err := behind.watch(); err != nil {
		return nil, err
	}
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
	handler, err := base.Serve(guarded)
	if err != nil {
		return nil, err
	}
	return api.SendOn(handler, node.Current), nil
}

// background is what a node needs for all that it does besides answering. The node itself does its work
// when one of the others is missing, so that is a notice in the health report.
type background struct {
	*unit.Base
	kernel   *trust.Kernel
	node     *replica.Node
	bus      *events.Bus
	settings config.Settings
	// askChain asks K13 whether it takes entries, and askKeys K18 whether it can use its keys.
	askChain, askKeys watch.Ask
}

// deliver lets the leader bring to others what a change of the halts means for them. K15 and the health
// report learn what waits.
func (b *background) deliver() {
	age := b.Telemetry.Gauge("outbox.age", "s", telemetry.Kind)
	start := func(name string, courier *deliver.Courier) {
		b.Go("deliver "+name, courier.Run)
		b.Health.AddNotice(name, courier.Fault)
		b.Telemetry.Before(func() { age.Set(courier.Waits().Seconds(), name) })
	}
	start("journal", deliver.NewJournal(b.node, journal.At(b.kernel.Evidence()), b.askChain, b.Log))
	start("announcements", deliver.NewAnnouncements(b.node, announcements.At(b.bus), b.Log))
	if b.settings.ActionTokens != "" { // otherwise nobody issues action tokens in this installation
		k19 := b.kernel.Client(revocations.Provider(b.settings.ActionTokens))
		start("revocations", deliver.NewRevocations(b.node, revocations.At(k19), b.Log))
	}
}

// watch lets the node hear and ask K13, ask K18, and hear what K15 finds.
func (b *background) watch() error {
	start := func(name string, component watch.Component) *watch.Watcher {
		watcher := watch.New(component, b.node, b.settings.Minutes, b.Log)
		b.Go("watch "+name, watcher.Run)
		b.Health.AddNotice(name, watcher.Fault)
		return watcher
	}
	chain := start("evidence chain", watch.Evidence(b.settings.EvidenceSilence, b.askChain))
	start("keys", watch.Keys(b.settings.KeysSilence, b.askKeys))
	if err := signals.Hear(b.bus, chain); err != nil {
		return err
	}
	return signals.Follow(b.bus, b.node)
}
