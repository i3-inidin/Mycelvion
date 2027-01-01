// Command k17-privacy: handles requests of data subjects and gives works councils and data protection their views.
package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"time"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/chain"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/exports"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/objects"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/rings"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/rounds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/setup"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/api"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/config"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/proof"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// texts is the purpose of K18 that seals what people write.
const texts = "k17.data"

const (
	// pause is the time between two looks whether something is due.
	pause = time.Minute
	// comparison is the time between two comparisons of the fact sheet with the configuration.
	comparison = 10 * time.Minute
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k17", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts is what the unit consists of.
type parts struct {
	kernel   *trust.Kernel
	rights   *decision.Client
	people   *identity.People
	journal  *journal.Journal
	holds    *postgres.Holds
	requests *postgres.Requests
	facts    *postgres.Facts
	pilots   *postgres.Pilots
	over     *postgres.Retention
	losses   *postgres.Losses
	// pause and comparison are the constants above, except in tests.
	pause      time.Duration
	comparison time.Duration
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
	chosen, err := config.Read(base.Settings)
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
		kernel: kernel, rights: kernel.Decisions(), pause: pause, comparison: comparison,
		journal: journal.New(database, journal.Chain{Write: kernel.Evidence(), Read: kernel.Written()}, bus,
			postgres.Told, base.Log),
	}
	service := kernel.Keys(false)
	records := postgres.Records{
		Database: database, Catalogue: api.Catalogue, Texts: service.Box(texts), Journal: made.journal,
		Comparison: postgres.NewComparison(), Now: time.Now,
	}
	made.holds, made.pilots = &postgres.Holds{Records: records}, &postgres.Pilots{Records: records}
	made.over = &postgres.Retention{Records: records, Keep: chosen.Keep, Log: base.Log}
	sources, err := exports.New(holders.All(), chosen.HolderAddresses, kernel.Client)
	if err != nil {
		return nil, err
	}
	late := base.Telemetry.Gauge("data-requests.delayed", "{request}", telemetry.Kind, telemetry.Provider)
	made.requests = &postgres.Requests{
		Records: records, Holders: registry(), Keys: rings.New(service),
		Objects: objects.New(kernel.Client(objects.Provider(chosen.ObjectsAddress)), api.Catalogue),
		Proofs:  proofs(base, kernel, service, chosen.CheckpointsAddress),
		Sources: sources,
		Measure: func(kind requests.Kind, holder string, count int) {
			late.Set(float64(count), string(kind), holder)
		},
		Remaining: remaining(base),
	}
	made.losses = &postgres.Losses{
		Records: records, Chain: made.journal, Requests: made.requests, Keep: chosen.Keep, Handled: chosen.Handled,
		Log: base.Log,
	}
	made.people = identity.NewPeople(
		kernel.Client(identity.Provider(chosen.FactsAddress)), made.losses, api.Catalogue)
	made.facts, err = sheet(kernel, chosen, records)
	return made, err
}

// remaining returns what measures the time that is left for the requests that are due first.
func remaining(base *unit.Base) func(map[requests.Kind]time.Duration) {
	level := base.Telemetry.Gauge("data-requests.remaining", "s", telemetry.Kind)
	return func(left map[requests.Kind]time.Duration) {
		level.Forget()
		for kind, each := range left {
			level.Set(each.Seconds(), string(kind))
		}
	}
}

// sheet returns the fact sheet, which is made from the catalogues of K03 and K10.
func sheet(kernel *trust.Kernel, chosen config.Config, records postgres.Records) (*postgres.Facts, error) {
	if length := utf8.RuneCountInString(chosen.Contact); length > facts.LongestContact {
		return nil, fmt.Errorf("CONTACT has %d characters, and %d are possible", length, facts.LongestContact)
	}
	rules := kernel.Client(decision.Provider(chosen.RulesAddress))
	models := kernel.Client(setup.Provider(chosen.ModelsAddress))
	return &postgres.Facts{Records: records, Setup: setup.New(rules, models, chosen.Contact)}, nil
}

// proofs returns the maker of the proof packages, with the evidence chain that has to prove them.
func proofs(base *unit.Base, kernel *trust.Kernel, service *keys.Service, checkpoints string) proof.Maker {
	return proof.Maker{
		Chain: &chain.Chain{
			Entries:     kernel.Client(evidence.Provider(base.Settings.Address("K13_ADDRESS"))),
			Checkpoints: kernel.Client(chain.Provider(checkpoints)),
			Keys:        service, Catalogue: api.Catalogue, Installation: base.Name.Installation,
		},
		Keys: service.DualSigner(proof.Purpose), Installation: base.Name.Installation, NotAsked: holders.NotAsked(),
	}
}

// registry returns the holders that every request asks (contract k17.holders.v1).
func registry() []requests.Holder {
	var found []requests.Holder
	for _, each := range holders.All() {
		holder := requests.Holder{Component: each.Component, First: each.First, Exports: each.Export != nil}
		for _, ring := range each.Rings {
			holder.Rings = append(holder.Rings, requests.Rings{
				Purpose: ring.Purpose, ByYear: ring.Per == holders.PerYearAndClass,
			})
		}
		found = append(found, holder)
	}
	return found
}

// serve answers the contract with the parts. No halt stops K17 itself; what needs K03 or K18 waits with
// them (K17 LLD 3.5). An operation without a handler answers that it is not built yet.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	made.journal.Attach(base)
	rounds.Start(base, "reviews of legal holds", made.pause, made.holds.Review)
	compared := made.losses.Comparison.First()
	rounds.Start(base, "comparisons with the evidence chain", made.pause, made.losses.Compare)
	rounds.Start(base, "requests of people", made.pause, rounds.After(compared, made.requests.Proceed))
	rounds.Start(base, "comparisons of the fact sheet", made.comparison, made.facts.Compare)
	rounds.Start(base, "pilots", made.pause, made.pilots.Look)
	rounds.Start(base, "deletions at the end of retention", made.pause, rounds.After(compared, made.over.Delete))
	handlers := api.Holds(made.holds, made.rights, made.people)
	maps.Copy(handlers, api.Requests(made.requests, made.rights, made.people))
	maps.Copy(handlers, api.Transparency(made.facts, made.rights))
	maps.Copy(handlers, api.PilotMode(made.pilots, made.rights))
	return base.Serve(made.kernel.Guarded(nil, server.Provided{Contract: api.Privacy, Handlers: handlers}))
}
