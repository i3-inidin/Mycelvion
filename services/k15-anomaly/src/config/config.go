// Package config reads the settings of the unit.
package config

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/domain/deviations"
)

// Settings say where the measurements are, how often the unit compares them, and what a finding is.
type Settings struct {
	// Store is the address of the program k15-metrics, Logs that of k15-logs, Traces that of k15-traces.
	Store, Logs, Traces string
	// Pause lies between two comparisons.
	Pause  time.Duration
	Limits deviations.Limits
}

// Read returns the settings. Faults are in the reader.
func Read(reader *config.Reader) Settings {
	return Settings{
		Store:  reader.Address("K15_METRICS_ADDRESS"),
		Logs:   reader.Address("K15_LOGS_ADDRESS"),
		Traces: reader.Address("K15_TRACES_ADDRESS"),
		Pause:  reader.Duration("ANOMALY_PAUSE", time.Minute, time.Second, 5*time.Minute),
		Limits: deviations.Limits{
			Events:    float64(reader.Number("ANOMALY_EVENTS", 20, 5, 1000)),
			Deviation: float64(reader.Number("ANOMALY_DEVIATION", 4, 2, 20)),
		},
	}
}
