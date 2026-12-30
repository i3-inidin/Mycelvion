// Command k21-reports: collects reports and findings, opens incidents and has their consequences carried out.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/api"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/config"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k21", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet. A unit
// whose configuration cannot work does not start.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	if _, err := config.Read(base.Settings); err != nil {
		return nil, err
	}
	if _, err := events.Connect(base, api.Report); err != nil {
		return nil, err
	}
	return base.Serve(kernel.Guarded(kernel.Halts(false),
		server.Provided{Contract: api.Incidents},
	))
}
