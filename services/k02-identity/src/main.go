// Command k02-identity is K02: it knows who somebody is, by the customer's IDM and nothing else, and
// issues the access tokens of the platform (K02 LLD).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/names"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// tokenPurpose is the key purpose of the access tokens that K02 itself is shown.
const tokenPurpose = "k02.access-token"

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit that answers the contract k02.identity.v1.
func component() unit.Component {
	return unit.Component{Workload: "k02", Version: version, Catalogue: api.Catalogue, Build: build}
}

// parts is what the units of K02 share.
type parts struct {
	chain       *evidence.Writer
	keys        *keys.Service
	directory   *directory.Directory
	people      *postgres.Directory
	revocations *postgres.Revocations
}

// connect builds the parts from the settings of the unit.
func connect(ctx context.Context, base *unit.Base) (*parts, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	chain, service := kernel.Evidence(), kernel.Keys(false)
	chosen, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	areas, err := chosen.DirectoryAreas()
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	changes := journal.New(database, chain, bus, base.Log)
	changes.Attach(base)
	people := postgres.NewDirectory(database, changes)
	return &parts{
		chain: chain, keys: service, people: people, revocations: postgres.NewRevocations(database),
		directory: directory.New(people, names.New(service), areas),
	}, nil
}

// build connects the unit.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	made, err := connect(ctx, base)
	if err != nil {
		return nil, err
	}
	return serve(base, made)
}

// serve answers the contract with the parts. K02 asks for no halt state: administrators must be able
// to sign in to end a halt, and every crossing checks halts itself (K02 LLD 7.4).
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	return base.Serve(server.Settings{
		Provided: []server.Provided{{
			Contract: api.Identity, Handlers: api.Directory(made.people, made.revocations),
		}},
		Verifier: &callctx.Verifier{
			Issuer: base.Settings.Address("ISSUER"), Audience: "k02", Cutoffs: made.revocations,
			Keys: func(ctx context.Context) (jose.KeySet, error) { return made.keys.KeySet(ctx, tokenPurpose) },
		},
		Recorder: made.chain,
	})
}
