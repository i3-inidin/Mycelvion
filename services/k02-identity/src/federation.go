// The way of people through K02: the connections to the customer's IDMs, and K02 as the OpenID provider
// of K01 (K02 LLD part 4).

package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

const (
	// clientPurpose is the key purpose of what a system outside the platform verifies: here the
	// statement with which K02 proves itself at an IDM.
	clientPurpose = "k02.external-token"
	// callbackPath leads people back from an IDM. Every connection has an address of its own, so that
	// the answer of one IDM cannot pass for that of another.
	callbackPath = "/v1/callback/"
	// keyPause is how long K02 waits before it asks K18 for the key again.
	keyPause = 10 * time.Second
)

// openIDMs opens every connection of the configuration over which people sign in, in their order. An
// IDM that does not answer keeps nothing else from working, so it is a notice in the health report.
func openIDMs(base *unit.Base, made *parts) error {
	if slices.ContainsFunc(made.connections, func(each config.Connection) bool { return each.SignIn != nil }) {
		askForKey(base, made)
	}
	for _, each := range made.connections {
		if each.SignIn == nil {
			continue
		}
		connection, err := idm.Open(settingsOf(each, made.address), made.keys.ExternalSigner(clientPurpose), base.Log)
		if err != nil {
			return err
		}
		made.idms = append(made.idms, connection)
		base.Health.AddNotice("sign-in over "+each.ID, connection.State)
		base.Go("sign-in over "+each.ID, connection.Run)
	}
	return nil
}

// settingsOf returns what the operator has decided for a connection, with the defaults of the contract.
func settingsOf(connection config.Connection, address string) idm.Settings {
	chosen := connection.SignIn
	settings := idm.Settings{
		ID: connection.ID, Issuer: connection.Issuer, Discovery: chosen.Discovery,
		ClientID: chosen.ClientID, Redirect: address + callbackPath + connection.ID,
		Anchor: chosen.TrustAnchor, Scopes: chosen.Scopes,
		SubjectClaim: chosen.SubjectClaim, GroupsClaim: chosen.GroupsClaim,
	}
	if settings.Scopes == nil {
		settings.Scopes = []string{"profile", "email"}
	}
	if settings.SubjectClaim == "" {
		settings.SubjectClaim = "sub"
	}
	if settings.GroupsClaim == "" {
		settings.GroupsClaim = "groups"
	}
	return settings
}

// issuers returns the issuer of every connection by its identifier.
func (p *parts) issuers() map[string]string {
	named := make(map[string]string, len(p.connections))
	for _, connection := range p.connections {
		named[connection.ID] = connection.Issuer
	}
	return named
}

// provider returns K02 as the OpenID provider of K01 (K02 LLD part 4, 3). The health report says for an hour when the
// answers of an IDM cannot be used, because the person themself can do nothing about it.
func (p *parts) provider(health *unit.Health) *signin.Provider {
	connections := make([]signin.IDM, len(p.idms))
	for index, connection := range p.idms {
		connections[index] = connection
	}
	made := signin.NewProvider(signin.Settings{
		Address: p.address, Clients: p.clients, Connections: connections,
		Directory: p.directory, Tickets: p.tickets, Records: p.journal,
	})
	for _, connection := range connections {
		health.AddNotice("answers of "+connection.ID(), func() error { return made.Trouble(connection.ID()) })
	}
	return made
}

// clientKeys returns the keys by which an IDM recognises K02, as K18 publishes them now: an IDM asks when it does not
// know the key of a statement.
func (p *parts) clientKeys(ctx context.Context) (jose.KeySet, error) {
	if len(p.idms) == 0 {
		return jose.KeySet{}, nil
	}
	set, err := p.keys.KeySetSince(ctx, clientPurpose, time.Now())
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return jose.KeySet{}, api.Catalogue.New("halted.keys", problem.WithCause(errNoKeyYet))
	}
	return set, err
}

// errNoKeyYet is the state before K18 has made the key.
var errNoKeyYet = errors.New("K18 has not made the key by which IDMs recognise K02 yet")

// clientKey is the key by which IDMs recognise K02. K18 makes it only when K02 asks for it (K18 LLD 3).
type clientKey struct {
	create func(ctx context.Context, purpose string) error
	// made is closed as soon as the key is there.
	made chan struct{}

	mu    sync.Mutex
	fault error
}

// newClientKey returns the key before anybody has asked for it.
func newClientKey(create func(ctx context.Context, purpose string) error) *clientKey {
	return &clientKey{create: create, made: make(chan struct{}), fault: errNoKeyYet}
}

// askForKey lets the unit ask K18 for the key.
func askForKey(base *unit.Base, made *parts) *clientKey {
	key := newClientKey(made.keys.CreateKey)
	base.Health.AddNotice("key for IDMs", key.State)
	base.Go("key for IDMs", key.Run)
	return key
}

// Run asks K18 for the key until it is there. One that exists already is as good.
func (k *clientKey) Run(ctx context.Context) error {
	for {
		asking, end := callctx.With(ctx, callctx.NewCall(directory.Purpose))
		err := k.create(asking, clientPurpose)
		end()
		k.mu.Lock()
		k.fault = err
		k.mu.Unlock()
		if err == nil {
			close(k.made)
			<-ctx.Done()
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(keyPause):
		}
	}
}

// wait returns as soon as the key is there or the unit ends.
func (k *clientKey) wait(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-k.made:
	}
}

// State returns nil as soon as the key is there.
func (k *clientKey) State() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.fault
}
