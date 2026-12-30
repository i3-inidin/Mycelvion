// What every unit tells K15 about itself (K15 LLD 1 and 2).

package unit

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/metrics"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

const (
	// collectorWorkload has the certificate of the collector.
	collectorWorkload = "k15-collector"
	// reportTimeout bounds one message to it.
	reportTimeout = 10 * time.Second
	// longestPause is the longest time between two reports. The alerts of K15 look at the last minutes, and
	// a unit that has said nothing for five of them counts as silent.
	longestPause = time.Minute
)

// errNoCollector is the notice of a unit that nobody observes.
var errNoCollector = errors.New("no collector is set (K15_COLLECTOR_ADDRESS)")

// collector says where a unit reports and how often. The address is empty when the installation has
// no collector.
type collector struct {
	address string
	pause   time.Duration
}

// collector reads the settings of the collector.
func (b *Base) collector() collector {
	chosen := collector{pause: b.Settings.Duration("TELEMETRY_INTERVAL", 10*time.Second, time.Second, longestPause)}
	if b.Settings.Optional("K15_COLLECTOR_ADDRESS", "") != "" {
		chosen.address = b.Settings.Address("K15_COLLECTOR_ADDRESS")
	}
	return chosen
}

// observe prepares the measurements of the unit and binds its log to the list of names that may leave
// it. The returned context carries the measurements to everything the unit does.
func (b *Base) observe(ctx context.Context, component Component, chosen collector) context.Context {
	if chosen.address != "" {
		b.Telemetry = telemetry.New(telemetry.Source{
			Installation: b.Name.Installation, Workload: component.Workload, Version: component.Version,
		})
	}
	b.Log = slog.New(b.Telemetry.Handler(b.Log.Handler()))
	b.ctx = telemetry.With(b.ctx, b.Telemetry)
	b.Health.AddNotice("telemetry", func() error {
		if b.Telemetry == nil {
			return errNoCollector
		}
		return b.Telemetry.Failure()
	})
	return telemetry.With(ctx, b.Telemetry)
}

// report sends the measurements to the collector until everything else of the unit has ended, so that
// the reason of its end arrives as well.
func (b *Base) report(chosen collector) {
	if b.Telemetry == nil {
		return
	}
	b.measureItself()
	send := telemetry.Over(&http.Client{
		Transport: b.Identity.Transport(collectorWorkload), Timeout: reportTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, chosen.address)
	ctx, end := context.WithCancel(context.WithoutCancel(b.ctx))
	var sending sync.WaitGroup
	sending.Go(func() { b.Telemetry.Run(ctx, chosen.pause, send) })
	b.lastReport = func() {
		end()
		sending.Wait()
	}
}

// measureItself sets the levels every unit has before each report.
func (b *Base) measureItself() {
	ready, notices := b.Telemetry.Gauge("ready", "{unit}"), b.Telemetry.Gauge("notices", "{notice}")
	certificate, clock := b.Telemetry.Gauge("certificate.remaining", "s"), b.Telemetry.Gauge("clock.error", "s")
	memory, tasks := b.Telemetry.Gauge("process.memory", "By"), b.Telemetry.Gauge("process.tasks", "{task}")
	b.Telemetry.Before(func() {
		report := b.Health.Report()
		ready.Set(map[bool]float64{true: 1}[report.Ready])
		notices.Set(float64(len(report.Notices)))
		certificate.Set(time.Until(b.Identity.Certificate().NotAfter).Seconds())
		if largest, known := clockError(); known {
			clock.Set(largest.Seconds())
		}
		samples := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/sched/goroutines:goroutines"}}
		metrics.Read(samples)
		memory.Set(float64(samples[0].Value.Uint64()))
		tasks.Set(float64(samples[1].Value.Uint64()))
	})
}
