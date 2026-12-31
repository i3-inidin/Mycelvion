// Command k15-anomaly compares what agents, tools, types of actions and components are refused, and what
// fails, with the same hour of the days before, and tells K14, K17 and K21 what is far more than usual.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/findings"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/measurements"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/api"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/config"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

// store is the program with the measurements of all units.
const store = "k15-metrics"

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k15-anomaly", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the store with the event transport. The unit provides no operations and asks nothing of
// the trust kernel, so it goes on while the installation is halted: that is when K14 needs it.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	settings := config.Read(base.Settings)
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err // with the faults of all settings
	}
	detector := deviations.New(
		measurements.New(settings.Store, base.Identity.Transport(store)),
		findings.NewTeller(bus, base.Telemetry, base.Log), settings.Limits, base.Log)
	days := base.Telemetry.Gauge("baseline.days", "{day}")
	base.Telemetry.Before(func() { days.Set(float64(detector.Days())) })
	base.Health.AddNotice("comparison", detector.Fault)
	base.Go("comparison", func(ctx context.Context) error { return detector.Run(ctx, settings.Pause) })
	return base.Serve(server.Settings{})
}
