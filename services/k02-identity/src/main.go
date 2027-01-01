// Command k02-identity is K02: it knows who somebody is, by the customer's IDM and nothing else, and
// issues the access tokens of the platform (K02 LLD).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/names"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/push"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// The key purposes: of access tokens, and of what the database has only sealed.
const (
	tokenPurpose = "k02.access-token"
	dataPurpose  = "k02.data"
)

// version is set when the image is built.
var version = "development"

func main() {
	own, err := component(settings.New("k02", os.LookupEnv).Optional("UNIT", tokenUnit))
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("ended with an error", "component", "k02", "error", err)
		os.Exit(1)
	}
	os.Exit(unit.Main(own, os.Args[1:]))
}

// The units of K02 (K02 LLD 7.1). They are the same program and share a database; each has a certificate
// under its own name and answers its own contract.
const (
	tokenUnit      = "token"
	directoryUnit  = "directory"
	reconcilerUnit = "reconciler"
)

// component describes one of the units.
func component(name string) (unit.Component, error) {
	switch name {
	case tokenUnit:
		return describe("k02", serve), nil
	case directoryUnit:
		return describe("k02-directory", serveDirectory), nil
	case reconcilerUnit:
		return describe("k02-reconciler", serveReconciler), nil
	}
	return unit.Component{}, fmt.Errorf("K02 has no unit %q", name)
}

// describe returns a unit by the name in its certificate and what it does with the parts.
func describe(workload string, answer func(*unit.Base, *parts) (unit.Handler, error)) unit.Component {
	return unit.Component{
		Workload: workload, Version: version, Catalogue: api.Catalogue,
		Build: func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
			made, err := connect(ctx, base)
			if err != nil {
				return nil, err
			}
			return answer(base, made)
		},
	}
}

// parts is what the units of K02 share.
type parts struct {
	address     string
	chain       *evidence.Writer
	keys        *keys.Service
	names       *names.Vault
	directory   *directory.Directory
	people      *postgres.Directory
	roles       directory.Roles
	revocations *postgres.Revocations
	journal     *journal.Journal
	database    *store.Store
	bus         *events.Bus
	tickets     *postgres.Tickets
	sessions    *signin.Sessions
	comparisons *postgres.Comparisons
	agents      *postgres.Agents
	delegations *postgres.Delegations
	changes     *postgres.Changes
	rules       agents.AreaRules
	// telling has the issuers of the IDMs that say who has left.
	telling     map[string]bool
	services    tokens.Services
	audiences   tokens.Audiences
	clients     signin.Clients
	connections []config.Connection
	pushing     *push.Connections
	// idms are the connections over which people sign in; only the unit that answers
	// k02.identity.v1 opens them.
	idms []*idm.Connection
}

// tokenKeys returns the keys that verify access tokens, as K18 publishes them now. A component asks for them when it
// has read a key that it does not know, and an older answer would let it refuse a good token (K02 LLD 4.3).
func (p *parts) tokenKeys(ctx context.Context) (jose.KeySet, error) {
	return p.keys.KeySetSince(ctx, tokenPurpose, time.Now())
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
	areas, err := made.choose(chosen)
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
	made.bus, made.database = bus, database
	made.journal = journal.New(database, made.chain, bus, base.Log)
	made.journal.Attach(base)
	made.people = postgres.NewDirectory(database, made.journal)
	made.revocations, made.tickets = postgres.NewRevocations(database), postgres.NewTickets(database)
	made.comparisons = postgres.NewComparisons(database, made.journal)
	words := made.keys.Box(dataPurpose)
	made.agents, made.delegations = postgres.NewAgents(database), postgres.NewDelegations(database, words)
	made.changes = postgres.NewChanges(database, base.Catalogue, made.journal, words)
	made.sessions = signin.NewSessions(made.tickets, postgres.NewSessions(database), chosen.SessionLimits())
	made.names = names.New(made.keys, postgres.NewIndexKey(database))
	made.directory = directory.New(made.people, made.names, areas, chosen.DirectoryRules())
	return made, nil
}

// choose keeps what the operator has decided, and returns by which rules people belong to areas.
func (p *parts) choose(chosen config.Configuration) (areas directory.Areas, err error) {
	if areas, p.roles, err = chosen.DirectoryPlaces(); err != nil {
		return areas, err
	}
	if p.services, err = chosen.TokenServices(); err != nil {
		return areas, err
	}
	if p.audiences, err = chosen.TokenAudiences(); err != nil {
		return areas, err
	}
	if p.clients, err = chosen.SignInClients(); err != nil {
		return areas, err
	}
	if p.rules, err = chosen.RulesForAgents(); err != nil {
		return areas, err
	}
	p.connections, p.telling = chosen.Connections, chosen.Telling()
	p.pushing, err = chosen.PushingIDMs()
	return areas, err
}

// serve answers the contract k02.identity.v1. K02 asks for no halt state: administrators must be able
// to sign in to end a halt, and every crossing checks halts itself (K02 LLD 7.4).
func serve(base *unit.Base, made *parts) (unit.Handler, error) {
	if err := openIDMs(base, made); err != nil {
		return nil, err
	}
	issuer := tokens.NewIssuer(tokens.Settings{
		Address: made.address, Services: made.services, Directory: made.people, Sessions: made.sessions,
		Records: journal.NewExchanges(made.chain), Signer: made.keys.Signer(tokenPurpose),
		Keys: made.keys.Published(tokenPurpose), Cutoffs: made.revocations, Audiences: made.audiences,
	})
	known, delegated, err := openAgents(base, made, issuer)
	if err != nil {
		return nil, err
	}
	requests, err := followRequests(base, made)
	if err != nil {
		return nil, err
	}
	handlers := api.Directory(api.Facts{
		People: made.people, Roles: made.roles, Services: made.services, Agents: known, Delegations: made.delegations,
	}, made.revocations)
	maps.Copy(handlers, api.Agents(known, made.changes))
	maps.Copy(handlers, api.Delegations(delegated, made.changes))
	maps.Copy(handlers, api.DataRequests(requests))
	maps.Copy(handlers, api.Groups(made.roles, made.people))
	maps.Copy(handlers, api.Lookups(made.issuers(), made.people))
	maps.Copy(handlers, api.Tokens(issuer, made.tokenKeys))
	maps.Copy(handlers, api.ClientKeys(made.clientKeys))
	maps.Copy(handlers, api.SignIn(made.provider(base.Health), base.Log))
	maps.Copy(handlers, api.Sessions(made.sessions))
	maps.Copy(handlers, api.Discovery(made.address))
	return base.Serve(server.Settings{
		Provided: []server.Provided{{Contract: api.Identity, Handlers: handlers, Forms: map[string]server.Form{
			"token": api.OAuth, "pushAuthorization": api.OAuth, "authorize": api.Page, "callback": api.Page,
		}, Strangers: map[string]server.Form{"token": api.Stranger}}},
		Verifier: &callctx.Verifier{
			Issuer: made.address, Audience: "k02", Cutoffs: made.revocations,
			Keys: made.keys.Published(tokenPurpose),
		},
		Recorder: made.chain,
	})
}
