// Command k10-quality-runner measures the models of the catalogue with the test sets of the product
// and hands in the results, by which the gateway chooses models (K10 LLD 5.2).
package main

import (
	"context"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/adapters/gateway"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-quality-runner/src/domain/measuring"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{
		Workload: "k10-quality-runner", Version: version, Catalogue: api.Catalogue, Build: build,
	}
}

// build connects the runner with the gateway. The unit has no operation; its server only says who it is.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	address := base.Settings.Address("K10_ADDRESS")
	pause := base.Settings.Duration("QUALITY_PAUSE", 5*time.Minute, time.Second, time.Hour)
	if err := base.Settings.Err(); err != nil {
		return nil, err
	}
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	sets, err := measuring.Sets()
	if err != nil {
		return nil, err
	}
	asked := gateway.New(kernel.Client(gateway.Provider(address)), base.Catalogue)
	runner := measuring.New(asked, sets, pause, base.Log)
	base.Go("measurements", runner.Run)
	base.Health.AddNotice("measurements", runner.Fault)
	return base.Serve(server.Settings{Recorder: kernel.Evidence()})
}
