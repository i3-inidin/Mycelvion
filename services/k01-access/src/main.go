// Command k01-access is K01, the only component that people and their programs reach from outside (K01
// LLD). It has two doors: units of the platform come in at one, with a certificate of the installation,
// everybody else at the other.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-service/door"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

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
	identity := kernel.Client(api.IdentityProvider(base.Settings.Address("K02_ADDRESS")))
	inside := kernel.Guarded(kernel.Halts(false), server.Provided{Contract: api.API})
	outside := inside
	outside.Provided, outside.Log = api.Outside(identity), outer.Log()
	answering, err := base.Serve(outside)
	if err != nil {
		return nil, err
	}
	outer.Serve(api.Front(answering))
	return base.Serve(inside)
}
