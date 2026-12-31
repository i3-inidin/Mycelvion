// Package findings tells the other components what the detector has found (contract k15.events.v1).
package findings

import (
	"context"
	"fmt"
	"log/slog"
	"math"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

// Teller implements deviations.Teller: it publishes a finding and leaves it in the log and in the
// measurements, where people see it.
type Teller struct {
	bus   *events.Bus
	log   *slog.Logger
	found telemetry.Counter
}

// anomaly is the content of the event.
type anomaly struct {
	Dimension deviations.Dimension `json:"dimension"`
	Subject   string               `json:"subject"`
	Metric    deviations.Metric    `json:"metric"`
	Code      string               `json:"code"`
	Value     float64              `json:"value"`
	Baseline  float64              `json:"baseline"`
	Z         float64              `json:"z"`
	Window    string               `json:"window"`
}

// NewTeller returns a teller. The counter begins with zero for everything that can be found, so that K15
// sees the first finding, too.
func NewTeller(bus *events.Bus, reporter *telemetry.Reporter, log *slog.Logger) *Teller {
	made := &Teller{bus: bus, log: log,
		found: reporter.Counter("anomalies.found", "{anomaly}", telemetry.Kind, telemetry.Outcome)}
	for _, dimension := range deviations.Dimensions {
		for _, metric := range deviations.Metrics {
			made.found.Add(0, string(dimension), string(metric))
		}
	}
	return made
}

// Tell implements deviations.Teller.
func (t *Teller) Tell(ctx context.Context, finding deviations.Finding) error {
	event, err := t.bus.New(wire.NewID(), "k15.anomaly", anomaly{
		Dimension: finding.Dimension, Subject: finding.Name, Metric: finding.Metric, Code: finding.Code,
		Value: finding.Events, Baseline: rounded(finding.Usual), Z: rounded(finding.Deviation),
		Window: fmt.Sprintf("PT%dM", int(finding.Window.Minutes())),
	})
	if err != nil {
		return err
	}
	if err := t.bus.Publish(ctx, event); err != nil {
		return err
	}
	t.found.Add(1, string(finding.Dimension), string(finding.Metric))
	t.log.Warn("anomaly found", nameOf(finding.Dimension), finding.Name, "outcome", string(finding.Metric),
		"code", finding.Code, "count", int(finding.Events), "id", string(event.ID))
	return nil
}

// nameOf returns the name of the attribute in which a line of the log has the subject.
func nameOf(dimension deviations.Dimension) string {
	if dimension == deviations.Component {
		return string(telemetry.Provider)
	}
	return string(dimension)
}

// rounded leaves two decimals; more would only pretend to be exact.
func rounded(number float64) float64 {
	return math.Round(number*100) / 100
}
