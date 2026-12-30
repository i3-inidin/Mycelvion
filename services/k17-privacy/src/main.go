// Command k17-privacy: handles requests of data subjects and gives works councils and data protection their views.
package main

import (
	"context"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/adapters/rounds"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/api"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/config"
)

// texts is the purpose of K18 that seals what people write.
const texts = "k17.data"

// pause is the time between two looks whether something is due.
const pause = time.Minute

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
	kernel  *trust.Kernel
	rights  *decision.Client
	people  *identity.People
	journal *journal.Journal
	holds   *postgres.Holds
	// pause is the constant above, except in tests.
	pause time.Duration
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
	chosen := config.Read(base.Settings)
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
		kernel: kernel, rights: kernel.Decisions(), pause: pause,
		people:  identity.NewPeople(kernel.Client(identity.Provider(chosen.FactsAddress)), api.Catalogue),
		journal: journal.New(database, kernel.Evidence(), bus, base.Log),
	}
	made.holds = &postgres.Holds{Records: postgres.Records{
		Database: database, Catalogue: api.Catalogue, Texts: kernel.Keys(false).Box(texts), Journal: made.journal,
		Now: time.Now,
	}}
	return made, nil
}

// serve answers the contract with the parts. No halt stops K17 itself; what needs K03 or K18 waits with
// them (K17 LLD 3.5). An operation without a handler answers that it is not built yet.
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	made.journal.Attach(base)
	rounds.Start(base, "reviews of legal holds", made.pause, made.holds.Review)
	handlers := api.Holds(made.holds, made.rights, made.people)
	return base.Serve(made.kernel.Guarded(nil, server.Provided{Contract: api.Privacy, Handlers: handlers}))
}
