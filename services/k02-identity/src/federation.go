// The connections to the customer's IDMs over which people sign in (K02 LLD part 4, 1).

package main

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
)

const (
	// clientPurpose is the key purpose of what a system outside the platform verifies: here the
	// statement with which K02 proves itself at an IDM.
	clientPurpose = "k02.external-token"
	// callbackPath leads people back from an IDM. Every connection has an address of its own, so that
	// the answer of one IDM cannot pass for that of another.
	callbackPath = "/v1/callback/"
)

// openIDMs opens every connection of the configuration over which people sign in. An IDM that does not
// answer keeps nothing else from working, so it is a notice in the health report.
func openIDMs(base *unit.Base, made *parts, connections []config.Connection) (map[string]*idm.Connection, error) {
	opened := map[string]*idm.Connection{}
	for _, each := range connections {
		if each.SignIn == nil {
			continue
		}
		connection, err := idm.Open(settingsOf(each, made.address), made.keys.ExternalSigner(clientPurpose), base.Log)
		if err != nil {
			return nil, err
		}
		opened[each.ID] = connection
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

// clientKeys returns the keys by which an IDM recognises K02. K18 makes them only when there is an IDM
// that needs them.
func (p *parts) clientKeys(ctx context.Context) (jose.KeySet, error) {
	if len(p.idms) == 0 {
		return jose.KeySet{}, nil
	}
	return p.keys.KeySet(ctx, clientPurpose)
}
