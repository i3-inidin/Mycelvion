// Command k15-anomaly compares what agents, tools, types of actions and components are refused, and what
// fails, with the same hour of the days before, and tells K14, K17 and K21 what is far more than usual. It
// also counts the lines and steps from which the collector of K15 had to take something away.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/findings"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/measurements"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/api"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/config"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/drops"
)

// The programs that keep what all units report: measurements, log lines and steps.
const (
	store  = "k15-metrics"
	logs   = "k15-logs"
	traces = "k15-traces"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k15-anomaly", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the stores with the event transport. The unit provides no operations and asks nothing of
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
	watch(base, measurements.NewMarks(
		measurements.Place{Address: settings.Logs, Transport: base.Identity.Transport(logs)},
		measurements.Place{Address: settings.Traces, Transport: base.Identity.Transport(traces)}))
	return base.Serve(server.Settings{})
}

// watch measures what the collector has taken away.
func watch(base *unit.Base, marks *measurements.Marks) {
	seen := drops.New(marks, base.Log)
	records := base.Telemetry.Gauge("telemetry.dropped", "{record}", telemetry.Caller, telemetry.Kind)
	base.Telemetry.Before(func() {
		records.Forget()
		for _, each := range seen.Found() {
			records.Set(each.Records, each.Unit, string(each.Kind))
		}
	})
	base.Health.AddNotice("marks of the collector", seen.Fault)
	base.Go("marks of the collector", seen.Run)
}
