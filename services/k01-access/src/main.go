// Command k01-access is K01, the only component that people and their programs reach from outside (K01
// LLD). It has two doors: units of the platform come in at one, with a certificate of the installation,
// everybody else at the other.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/announce"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/application"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/datarequests"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/notices"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/openid"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// dataPurpose is the key purpose of what the unit keeps in its database.
const dataPurpose = "k01.data"

// haltsPerMinute is how often a person can ask for halts, order or end one with one client: more than anybody
// needs, so it is no setting.
const haltsPerMinute = 120

// What is set when the image is built: the version, and the digest of the web application in the image.
var (
	version           = "development"
	applicationDigest string
)

// applicationPlace is where the image has the web application.
var applicationPlace = "/application"

// examining is the argument with which the build of the image lets the program look at the files.
const examining = "-check-application"

func main() {
	arguments := os.Args[1:]
	if slices.Equal(arguments, []string{examining}) {
		os.Exit(examined(os.Stderr))
	}
	os.Exit(unit.Main(component(), arguments))
}

// examined says whether the unit could start with the web application in the image, as an exit code.
func examined(report io.Writer) int {
	if _, err := given(); err != nil {
		_, _ = fmt.Fprintln(report, err)
		return 1
	}
	return 0
}

// given returns the web application in the image.
func given() (*application.Application, error) {
	found, err := application.Load(os.DirFS(applicationPlace), applicationDigest)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", applicationPlace, err)
	}
	return found, nil
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k01", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit and opens both doors. Without the web application it does not start.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	pages, err := given()
	if err != nil {
		return nil, err
	}
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	outer, err := door.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	made, err := connect(ctx, base, kernel)
	if err != nil {
		return nil, err
	}
	requests, err := made.requests()
	if err != nil {
		return nil, err
	}
	halts := kernel.Halts(false)
	inside := kernel.Guarded(halts, api.Inside(requests, made.messages)...)
	services, err := made.services(inside.Verifier)
	if err != nil {
		return nil, err
	}
	services.Application, services.Halts = pages, halts
	outside := inside
	outside.Log, outside.Provided, outside.UnknownForm = outer.Log(), api.Outside(services), api.Nothing
	answering, err := base.Serve(outside)
	if err != nil {
		return nil, err
	}
	outer.Serve(api.Protected(answering))
	return base.Serve(inside)
}

// parts is what the unit works with at both doors.
type parts struct {
	base     *unit.Base
	kernel   *trust.Kernel
	database *store.Store
	// box seals what the unit keeps, calls asks K02, and entries writes about sessions into the evidence
	// chain.
	box     *keys.Box
	calls   *client.Client
	entries *journal.Sessions
	// signedIn has the sessions of everybody, messages is what people are to be told.
	signedIn *postgres.Sessions
	messages *postgres.Messages
}

// connect prepares them. The others hear of the end of a session as long as the unit runs.
func connect(ctx context.Context, base *unit.Base, kernel *trust.Kernel) (*parts, error) {
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	made := &parts{
		base: base, kernel: kernel, database: database, box: kernel.Keys(false).Box(dataPurpose),
		calls:   kernel.Client(tokens.Provider(base.Settings.Address("K02_ADDRESS"))),
		entries: journal.NewSessions(kernel.Evidence()),
	}
	ends := announce.NewEnds(database, made.entries, made.calls, base.Log)
	ends.Attach(base)
	made.signedIn = postgres.NewSessions(database, made.box, ends)
	made.messages = postgres.NewMessages(database, made.box, api.Catalogue)
	return made, nil
}

// requests lets the unit carry out the requests of people about their own data, tell them what follows from
// the events of others, and forget messages that nobody needs any more. K17 knows what has to stay.
func (p *parts) requests() (*datarequests.Requests, error) {
	calls := p.kernel.Client(privacy.Provider(p.base.Settings.Address("K17_ADDRESS")))
	bus, err := events.Connect(p.base, nil)
	if err != nil {
		return nil, err
	}
	holds, err := privacy.NewHolds(p.base.Name.Component, calls)
	if err != nil {
		return nil, err
	}
	retention := postgres.NewRetention(p.database, holds)
	p.base.Health.AddNotice("end of retention", retention.Overdue)
	sweeps(p.base, "end of retention", time.Hour, retention.Forget)
	told := notices.New(p.messages, p.calls)
	if err := told.Follow(bus); err != nil {
		return nil, err
	}
	p.base.Health.AddNotice("people to tell", told.Lacking)
	sweeps(p.base, "people to tell", time.Minute, told.Look)
	return datarequests.Follow(p.base, privacy.Parts{
		Calls: calls, Database: p.database, Bus: bus, Own: api.Internal, Ended: told.Ended,
	}, postgres.NewPeople(p.signedIn, p.messages))
}

// services returns what the outer door works with.
func (p *parts) services(verifier *callctx.Verifier) (api.Services, error) {
	settings, k02 := p.base.Settings, p.base.Settings.Address("K02_ADDRESS")
	limits := limit.New(postgres.NewCounts(p.database), map[limit.Kind]int{
		limit.Calls:     settings.Number("CALLS_PER_MINUTE", 600, 1, 100_000),
		limit.Questions: settings.Number("QUESTIONS_PER_MINUTE", 60, 1, 10_000),
		limit.Halts:     haltsPerMinute,
	})
	provider, err := openid.New(tokens.Endpoint{Calls: p.calls, Address: k02}, verifier, api.Catalogue)
	if err != nil {
		return api.Services{}, err
	}
	sessions := session.New(p.signedIn, provider, p.entries, p.base.Log)
	sweeps(p.base, "sweep", time.Minute, sessions.Expire, limits.Forget)
	return api.Services{
		Identity:   p.kernel.Client(api.IdentityProvider(k02)),
		Directory:  p.kernel.Client(api.DirectoryProvider(settings.Address("K02_DIRECTORY_ADDRESS"))),
		Agents:     p.calls,
		Components: components(p.base, p.kernel),
		SignIns:    signin.New(verifier.Issuer, provider, postgres.NewAttempts(p.database, p.box), sessions),
		Sessions:   sessions, Limits: limits, Messages: p.messages, Refusals: p.kernel.Evidence(),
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
