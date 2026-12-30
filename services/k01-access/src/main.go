// Command k01-access is K01, the only component that people and their programs reach from outside (K01
// LLD). It has two doors: units of the platform come in at one, with a certificate of the installation,
// everybody else at the other.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/openid"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// dataPurpose is the key purpose of what the unit keeps in its database.
const dataPurpose = "k01.data"

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k01", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit and opens both doors. An operation without a handler answers that it is not
// built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	outer, err := door.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	k02, box := base.Settings.Address("K02_ADDRESS"), kernel.Keys(false).Box(dataPurpose)
	inside := kernel.Guarded(kernel.Halts(false), server.Provided{Contract: api.API})
	provider, err := openid.New(
		tokens.Endpoint{Calls: kernel.Client(tokens.Provider(k02)), Address: k02}, inside.Verifier, api.Catalogue)
	if err != nil {
		return nil, err
	}
	sessions := session.New(
		postgres.NewSessions(database, box), provider, journal.NewSessions(kernel.Evidence()))
	people := signin.New(inside.Verifier.Issuer, provider, postgres.NewAttempts(database, box), sessions)
	outside := inside
	outside.Log = outer.Log()
	outside.Provided = api.Outside(kernel.Client(api.IdentityProvider(k02)), people, sessions)
	answering, err := base.Serve(outside)
	if err != nil {
		return nil, err
	}
	outer.Serve(api.Front(answering))
	return base.Serve(inside)
}
