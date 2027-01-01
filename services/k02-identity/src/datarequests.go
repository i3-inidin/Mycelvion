// How the unit that answers k02.identity.v1 hears of the requests of people (K02 LLD 3.7).

package main

import (
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/datarequests"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
)

// followRequests connects the requests with K17. K17 needs the tokens of K02 before it is ready, so K02 is
// ready without it (I-23); requests wait until it answers.
func followRequests(base *unit.Base, made *parts) (*datarequests.Desk, error) {
	k17 := privacy.Provider(base.Settings.Address("K17_ADDRESS"))
	return datarequests.Follow(base, privacy.Parts{
		Calls: calls(base, k17, nil), Database: made.database, Bus: made.bus, Own: api.Identity,
	}, datarequests.Sources{Names: made.names, Delegated: made.delegations}, made.journal)
}
