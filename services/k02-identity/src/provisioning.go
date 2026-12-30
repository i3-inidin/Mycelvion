// The unit k02-directory: here the customer's IDM pushes its people (K02 LLD 6.1 and 7.1).

package main

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api/scim"
)

// serveDirectory answers the contract k02.scim.v1. That the token of an IDM ends soon is a notice in the
// health report: the people of the other IDMs still arrive.
func serveDirectory(base *unit.Base, made *parts) (unit.Handler, error) {
	for _, idm := range made.pushing.All() {
		base.Health.AddNotice("SCIM of "+idm.ID, func() error { return idm.Ending(time.Now()) })
	}
	return base.Serve(server.Settings{
		Provided: []server.Provided{scim.New(made.address, made.directory, made.pushing).Provided()},
		Recorder: made.chain,
	})
}
