// Command k01-access is K01, the only component that people and their programs reach from outside (K01
// LLD). It has two doors: units of the platform come in at one, with a certificate of the installation,
// everybody else at the other.
package main

import (
	"context"
	"os"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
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
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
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
	services, err := connect(ctx, base, kernel, inside.Verifier)
	if err != nil {
		return nil, err
	}
	outside := inside
	outside.Log, outside.Provided = outer.Log(), api.Outside(services)
	answering, err := base.Serve(outside)
	if err != nil {
		return nil, err
	}
	outer.Serve(api.Front(answering))
	return base.Serve(inside)
}

// connect returns what the outer door works with.
func connect(
	ctx context.Context, base *unit.Base, kernel *trust.Kernel, verifier *callctx.Verifier,
) (api.Services, error) {
	k02, most := base.Settings.Address("K02_ADDRESS"), map[limit.Kind]int{
		limit.Calls:     base.Settings.Number("CALLS_PER_MINUTE", 600, 1, 100_000),
		limit.Questions: base.Settings.Number("QUESTIONS_PER_MINUTE", 60, 1, 10_000),
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return api.Services{}, err
	}
	box, limits := kernel.Keys(false).Box(dataPurpose), limit.New(postgres.NewCounts(database), most)
	calls, entries := kernel.Client(tokens.Provider(k02)), journal.NewSessions(kernel.Evidence())
	provider, err := openid.New(tokens.Endpoint{Calls: calls, Address: k02}, verifier, api.Catalogue)
	if err != nil {
		return api.Services{}, err
	}
	ends := announce.NewEnds(database, entries, calls, base.Log)
	ends.Attach(base)
	sessions := session.New(postgres.NewSessions(database, box, ends), provider, entries)
	base.Go("sweep", func(ctx context.Context) error {
		report := func(err error) { base.Log.Warn("what is over is still there", "error", err) }
		return sweep(ctx, report, sessions.Expire, limits.Forget)
	})
	return api.Services{
		Identity:   kernel.Client(api.IdentityProvider(k02)),
		Directory:  kernel.Client(api.DirectoryProvider(base.Settings.Address("K02_DIRECTORY_ADDRESS"))),
		Components: components(base, kernel),
		SignIns:    signin.New(verifier.Issuer, provider, postgres.NewAttempts(database, box), sessions),
		Sessions:   sessions, Limits: limits,
	}, nil
}

// components returns a client for each component that answers people, by its number.
func components(base *unit.Base, kernel *trust.Kernel) map[string]*client.Client {
	clients := map[string]*client.Client{}
	for _, provider := range api.Components {
		provider.Address = base.Settings.Address(strings.ToUpper(provider.Workload) + "_ADDRESS")
		clients[provider.Workload] = kernel.Client(provider)
	}
	return clients
}
