// Command k01-access is K01, the only component that people and their programs reach from outside (K01
// LLD). It has two doors: units of the platform come in at one, with a certificate of the installation,
// everybody else at the other.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/announce"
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
	inside := kernel.Guarded(kernel.Halts(false), server.Provided{Contract: api.API})
	people, sessions, err := application(ctx, base, kernel, inside.Verifier)
	if err != nil {
		return nil, err
	}
	outside := inside
	outside.Log = outer.Log()
	outside.Provided = api.Outside(
		kernel.Client(api.IdentityProvider(base.Settings.Address("K02_ADDRESS"))), people, sessions)
	answering, err := base.Serve(outside)
	if err != nil {
		return nil, err
	}
	outer.Serve(api.Front(answering))
	return base.Serve(inside)
}

// application connects what lets people sign in to the web application and keeps them signed in.
func application(
	ctx context.Context, base *unit.Base, kernel *trust.Kernel, verifier *callctx.Verifier,
) (*signin.Service, *session.Service, error) {
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, nil, err
	}
	k02, box := base.Settings.Address("K02_ADDRESS"), kernel.Keys(false).Box(dataPurpose)
	calls, entries := kernel.Client(tokens.Provider(k02)), journal.NewSessions(kernel.Evidence())
	provider, err := openid.New(tokens.Endpoint{Calls: calls, Address: k02}, verifier, api.Catalogue)
	if err != nil {
		return nil, nil, err
	}
	ends := announce.NewEnds(database, entries, calls, base.Log)
	ends.Attach(base)
	sessions := session.New(postgres.NewSessions(database, box, ends), provider, entries)
	base.Go("ends of sessions", func(ctx context.Context) error {
		return sessions.Sweep(ctx, func(err error) { base.Log.Warn("sessions that are over wait", "error", err) })
	})
	return signin.New(verifier.Issuer, provider, postgres.NewAttempts(database, box), sessions), sessions, nil
}
