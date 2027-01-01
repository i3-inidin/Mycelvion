// Command k09-ingest: takes in originals, stores them encrypted and has them processed for the search.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/embedding"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/fulltext"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/journal"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/originals"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/vectors"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/choice"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/extraction"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/people"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/config"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/comparison"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k09-ingest", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	chosen := config.Read(base.Settings)
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	directory, chain := kernel.Client(tokens.Provider(base.Settings.Address("K02_ADDRESS"))), kernel.Evidence()
	own := kernel.Keys(false)
	keeper := originals.NewKeeper(own, originals.Open(base), api.Catalogue)
	service := &ingest.Service{
		Originals: keeper, Chain: chain, Classes: kernel.Catalogues(), People: people.New(directory, api.Catalogue),
		Problems: api.Catalogue, Log: base.Log, Backlog: chosen.Backlog,
	}
	halts := kernel.Halts(false)
	settings := kernel.Guarded(halts)
	database, err := records.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	told := journal.Attach(base, database, bus)
	if err := choice.Follow(bus, database.ChoiceChanged); err != nil {
		return nil, err
	}
	deletions := &deletion.Service{Records: database, Chain: chain, Journal: told}
	service.Records, service.Journal, service.Deletions = database, told, deletions
	settings.Gate = deletion.Attach(base, halts, kernel.Written(), database, deletions)
	if chosen.Workers > 0 {
		gateway := kernel.Client(embedding.Provider(base.Settings.Address("K10_ADDRESS")))
		words, meaning := fulltext.Open(base), vectors.Open(base)
		work(base, chosen.Workers, &derivation.Service{
			Records: database, Originals: keeper, Sealed: own.Box(knowledge.Sealing), Texts: extraction.Open(base),
			Index: words, Vectors: meaning, Models: embedding.New(gateway, api.Catalogue),
			Classes: kernel.Catalogues(), Chain: chain, Gate: halts, Problems: api.Catalogue, Log: base.Log,
		})
		compare(base, &comparison.Service{
			Records: database, Words: words, Vectors: meaning, Gate: halts, Problems: api.Catalogue, Log: base.Log,
		})
	}
	settings.BodyLimit, settings.InFlight = chosen.BodyLimit, chosen.InFlight
	settings.Provided = []server.Provided{
		{Contract: api.Ingest, Handlers: api.Deliveries(service, database.Once)},
	}
	return base.Serve(settings)
}

// compare starts the comparison of the indexes with the metadata. It needs the workers, which remove what it finds.
func compare(base *unit.Base, service *comparison.Service) {
	strays := base.Telemetry.Counter("index.strays", "{object}")
	service.Strays = func(count int) { strays.Add(count) }
	base.Go("comparison of the indexes", func(ctx context.Context) error {
		if err := base.Ready(ctx); err != nil {
			return err
		}
		return service.Run(ctx)
	})
}

// work starts the workers of the derivation, as many for each kind of work, and the count of what they have
// left.
func work(base *unit.Base, workers int, service *derivation.Service) {
	service.Waiting = base.Telemetry.Gauge("work.waiting", "{job}", telemetry.Kind)
	service.Refused = base.Telemetry.Gauge("work.refused", "{job}", telemetry.Kind)
	service.GivenUp = base.Telemetry.Gauge("work.given_up", "{job}", telemetry.Kind)
	base.Go("count of the work", service.Count)
	for _, kind := range knowledge.Works {
		for range workers {
			base.Go("derivation, "+string(kind), func(ctx context.Context) error {
				if err := base.Ready(ctx); err != nil {
					return err
				}
				return service.Work(ctx, kind)
			})
		}
	}
}
