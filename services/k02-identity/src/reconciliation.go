// The unit k02-reconciler: it compares the directory with what the customer's IDMs list (K02 LLD 6.3 and
// 7.1).

package main

import (
	"cmp"
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/config"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"
)

// standardInterval is the time between two comparisons if the operator says nothing else, in minutes.
const standardInterval = 15

// serveReconciler asks every IDM that the configuration lets K02 list; it answers no contract itself. That
// an IDM does not say who is there is a notice in the health report: the others are still compared.
func serveReconciler(base *unit.Base, made *parts) (unit.Handler, error) {
	var key *clientKey
	for _, each := range made.connections {
		if each.Listing == nil {
			continue
		}
		if key == nil {
			key = askForKey(base, made)
		}
		comparisons, err := made.reconciler(base, each)
		if err != nil {
			return nil, err
		}
		base.Health.AddNotice("comparison with "+each.ID, comparisons.State)
		base.Go("comparison with "+each.ID, func(ctx context.Context) error {
			key.wait(ctx) // Without the key, the first comparison would fail for nothing.
			return comparisons.Run(ctx)
		})
	}
	return base.Serve(server.Settings{Recorder: made.chain})
}

// reconciler returns what compares the directory with the IDM of a connection.
func (p *parts) reconciler(base *unit.Base, connection config.Connection) (*reconcile.Reconciler, error) {
	there, err := idm.Open(settingsOf(connection, p.address), p.keys.ExternalSigner(clientPurpose), base.Log)
	if err != nil {
		return nil, err
	}
	chosen := connection.Listing
	minutes := cmp.Or(chosen.IntervalMinutes, standardInterval)
	return reconcile.New(
		reconcile.Connection{
			ID: connection.ID, Issuer: connection.Issuer, Interval: time.Duration(minutes) * time.Minute,
		},
		there.Listing(idm.ListingSettings{
			Address: chosen.Address, Scopes: chosen.Scopes, SubjectAttribute: chosen.SubjectAttribute,
		}),
		p.directory, p.comparisons, base.Log), nil
}
