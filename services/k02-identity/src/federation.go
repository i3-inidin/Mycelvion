// The way of people through K02: the connections to the customer's IDMs, and K02 as the OpenID provider
// of K01 (K02 LLD part 4).

package main

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

const (
	// clientPurpose is the key purpose of what a system outside the platform verifies: here the
	// statement with which K02 proves itself at an IDM.
	clientPurpose = "k02.external-token"
	// callbackPath leads people back from an IDM. Every connection has an address of its own, so that
	// the answer of one IDM cannot pass for that of another.
	callbackPath = "/v1/callback/"
)

// openIDMs opens every connection of the configuration over which people sign in, in their order. An
// IDM that does not answer keeps nothing else from working, so it is a notice in the health report.
func openIDMs(base *unit.Base, made *parts, connections []config.Connection) ([]*idm.Connection, error) {
	var opened []*idm.Connection
	for _, each := range connections {
		if each.SignIn == nil {
			continue
		}
		connection, err := idm.Open(settingsOf(each, made.address), made.keys.ExternalSigner(clientPurpose), base.Log)
		if err != nil {
			return nil, err
		}
		opened = append(opened, connection)
		base.Health.AddNotice("sign-in over "+each.ID, connection.State)
		base.Go("sign-in over "+each.ID, connection.Run)
	}
	return opened, nil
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

// provider returns K02 as the OpenID provider of K01 (K02 LLD part 4, 3).
func (p *parts) provider() *signin.Provider {
	connections := make([]signin.IDM, len(p.idms))
	for index, connection := range p.idms {
		connections[index] = connection
	}
	return signin.NewProvider(signin.Settings{
		Address: p.address, Clients: p.clients, Connections: connections,
		Directory: p.directory, Tickets: p.tickets, Records: p.journal,
	})
}

// clientKeys returns the keys by which an IDM recognises K02. K18 makes them only when there is an IDM
// that needs them.
func (p *parts) clientKeys(ctx context.Context) (jose.KeySet, error) {
	if len(p.idms) == 0 {
		return jose.KeySet{}, nil
	}
	return p.keys.KeySet(ctx, clientPurpose)
}
