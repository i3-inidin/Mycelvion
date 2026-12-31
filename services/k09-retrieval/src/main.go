// Command k09-retrieval: finds passages, originals and availability; every hit has its own decision.
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/embedding"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/fulltext"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/journal"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/originals"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/statement"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/vectors"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/adapters/requests"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/administration"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/erasure"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/statements"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k09", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	chain, classes, decisions := kernel.Evidence(), kernel.Catalogues(), kernel.Decisions()
	gateway := kernel.Client(embedding.Provider(base.Settings.Address("K10_ADDRESS")))
	sealing := kernel.Keys(false)
	texts := sealing.Box(knowledge.Sealing)
	changes := &administration.Service{Chain: chain, Classes: classes, Problems: api.Catalogue}
	questions := &retrieval.Service{
		Index: fulltext.Open(base), Vectors: vectors.Open(base), Models: embedding.New(gateway, api.Catalogue),
		Rights: decisions, Chain: chain, Classes: classes, Texts: texts,
		Originals: originals.NewKeeper(sealing, originals.Open(base), api.Catalogue),
		Problems:  api.Catalogue, Log: base.Log,
	}
	halts := kernel.Halts(false)
	settings := kernel.Guarded(halts)
	database, err := records.Open(ctx, base, privacy.Tables())
	if err != nil {
		return nil, err
	}
	told := journal.Attach(base, database, bus)
	changes.Records, changes.Journal, questions.Records = database, told, database
	deletions := &deletion.Service{Records: database, Chain: chain, Journal: told}
	erasures := &erasure.Service{Records: database, Deletions: deletions, Problems: api.Catalogue}
	authors := &statements.Service{
		Records: database, Readings: questions, Rights: decisions, Classes: classes, Texts: texts,
		Changes: &statement.Service{Records: database, Chain: chain, Journal: told}, Problems: api.Catalogue,
	}
	settings.Gate = deletion.Attach(base, halts, kernel.Written(), database, deletions)
	desk := &requests.Desk{
		Records: database, Deletions: deletions, Originals: questions.Originals, Texts: texts, Gate: settings.Gate,
	}
	err = desk.Open(base, privacy.Parts{
		Calls:    kernel.Client(privacy.Provider(base.Settings.Address("K17_ADDRESS"))),
		Database: database.Store, Bus: bus, Own: api.Retrieval,
	})
	if err != nil {
		return nil, err
	}
	handlers := api.Administration(database, decisions, changes)
	maps.Copy(handlers, api.Questions(questions))
	maps.Copy(handlers, api.Deletions(database, erasures))
	maps.Copy(handlers, api.Statements(database, authors))
	maps.Copy(handlers, api.Exports(desk))
	settings.Provided = []server.Provided{
		{Contract: api.Retrieval, Handlers: handlers}, {Contract: api.Availability},
	}
	return base.Serve(settings)
}
