// Command k18-secrets: keeps the credentials that components hold for systems outside, sealed, and gives
// each only to its holder.
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/sealing"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/adapters/upkeep"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/config"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k18-secrets", Version: version, Catalogue: api.Catalogue, Build: build}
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
	// Nothing goes on during a halt: a holder has no use for its credential then (K14 LLD 3.9).
	settings := kernel.Guarded(kernel.Halts(false))
	entries, written, decisions := kernel.Evidence(), kernel.Written(), kernel.Decisions()
	seals := sealing.New(kernel.Keys(false))
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	chain := journal.New(database, entries, written, bus, base.Log)
	chain.Attach(base)
	stored := postgres.New(database, chain)
	duties := upkeep.New(secrets.NewUpkeep(stored, stored, chain), chosen.Upkeep, base.Log)
	duties.Attach(base)
	handlers := api.Holders(secrets.NewCustody(stored, seals, chain, api.Catalogue, chosen.CacheTime))
	people := secrets.NewAdministration(stored, seals, chain, api.Catalogue)
	maps.Copy(handlers, api.Administration(people, decisions))
	settings.Provided = []server.Provided{{
		Contract: api.Secrets, Handlers: api.WhenKnown(duties.Current, handlers),
	}}
	return base.Serve(settings)
}
