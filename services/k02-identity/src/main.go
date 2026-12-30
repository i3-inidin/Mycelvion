// Command k02-identity is K02: it knows who somebody is, by the customer's IDM and nothing else, and
// issues the access tokens of the platform (K02 LLD).
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/names"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// tokenPurpose is the key purpose of access tokens.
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
	address     string
	chain       *evidence.Writer
	keys        *keys.Service
	directory   *directory.Directory
	people      *postgres.Directory
	revocations *postgres.Revocations
	journal     *journal.Journal
	tickets     *postgres.Tickets
	sessions    *signin.Sessions
	services    tokens.Services
	clients     signin.Clients
	idms        []*idm.Connection
}

// tokenKeys returns the keys that verify access tokens.
func (p *parts) tokenKeys(ctx context.Context) (jose.KeySet, error) {
	return p.keys.KeySet(ctx, tokenPurpose)
}

// connect builds the parts from the settings of the unit.
func connect(ctx context.Context, base *unit.Base) (*parts, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	made := &parts{address: base.Settings.Address("ISSUER"), chain: kernel.Evidence(), keys: kernel.Keys(false)}
	chosen, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	areas, err := chosen.DirectoryAreas()
	if err != nil {
		return nil, err
	}
	if made.services, err = chosen.TokenServices(); err != nil {
		return nil, err
	}
	if made.clients, err = chosen.SignInClients(); err != nil {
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
	made.journal = journal.New(database, made.chain, bus, base.Log)
	made.journal.Attach(base)
	made.people = postgres.NewDirectory(database, made.journal)
	made.revocations, made.tickets = postgres.NewRevocations(database), postgres.NewTickets(database)
	made.sessions = signin.NewSessions(made.tickets, postgres.NewSessions(database), chosen.SessionLimits())
	made.directory = directory.New(made.people, names.New(made.keys), areas, chosen.AllowedGroups())
	made.idms, err = openIDMs(base, made, chosen.Connections)
	return made, err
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
	issuer := tokens.NewIssuer(tokens.Settings{
		Address: made.address, Services: made.services, Directory: made.people, Sessions: made.sessions,
		Records: journal.NewExchanges(made.chain), Signer: made.keys.Signer(tokenPurpose),
		Keys: made.tokenKeys, Cutoffs: made.revocations,
	})
	handlers := api.Directory(made.people, made.services, made.revocations)
	maps.Copy(handlers, api.Tokens(issuer, made.tokenKeys))
	maps.Copy(handlers, api.ClientKeys(made.clientKeys))
	maps.Copy(handlers, api.SignIn(made.provider(), base.Log))
	maps.Copy(handlers, api.Sessions(made.sessions))
	maps.Copy(handlers, api.Discovery(made.address))
	return base.Serve(server.Settings{
		Provided: []server.Provided{{Contract: api.Identity, Handlers: handlers, Forms: map[string]server.Form{
			"token": api.OAuth, "pushAuthorization": api.OAuth, "authorize": api.Page, "callback": api.Page,
		}}},
		Verifier: &callctx.Verifier{
			Issuer: made.address, Audience: "k02", Cutoffs: made.revocations, Keys: made.tokenKeys,
		},
		Recorder: made.chain,
	})
}
