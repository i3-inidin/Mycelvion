// Package config reads the settings of a companion.
package config

import (
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// Settings say which program the companion serves and for whom.
type Settings struct {
	Program *url.URL
	// Callers are the workloads that use the program.
	Callers []string
	// HealthPath is what the companion asks the program for to see whether it works.
	HealthPath string
	// InFlight bounds the requests at a time, BodyLimit the bytes of one, and Time how long one takes.
	InFlight  int
	BodyLimit int64
	Time      time.Duration
}

// Read returns the settings. Faults are in the reader.
func Read(reader *config.Reader) Settings {
	return Settings{
		Program:    &url.URL{Scheme: "http", Host: reader.Endpoint("PROGRAM_ADDRESS")},
		Callers:    strings.Split(reader.Text("PROGRAM_CALLERS"), ","),
		HealthPath: reader.Text("PROGRAM_HEALTH"),
		InFlight:   reader.Number("PROGRAM_IN_FLIGHT", 64, 1, 1024),
		BodyLimit:  int64(reader.Number("PROGRAM_BODY_MB", 64, 1, 1024)) << 20,
		Time:       reader.Duration("PROGRAM_TIME", 2*time.Minute, time.Second, time.Hour),
	}
}
