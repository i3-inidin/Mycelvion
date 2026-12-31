// Package config reads the settings of a companion.
package config

import (
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// Settings say which program the companion serves, for whom, and whom the program calls.
type Settings struct {
	Program *url.URL
	// Paths are other addresses of the program, by the paths that it answers there.
	Paths map[string]*url.URL
	// Callers are the workloads that use the program.
	Callers []string
	// HealthPath is what the companion asks the program for to see whether it works.
	HealthPath string
	// Reaches are the addresses of the workloads that the program calls, and Outbound is where it asks
	// the companion for them. Both are empty when the program calls nobody.
	Reaches  map[string]*url.URL
	Outbound string
	// Database is where the program asks the companion for its database, empty when it has none.
	Database string
	// InFlight bounds the requests at a time, BodyLimit the bytes of one, and Time how long one takes.
	InFlight  int
	BodyLimit int64
	Time      time.Duration
}

// Read returns the settings. Faults are in the reader.
func Read(reader *config.Reader) Settings {
	settings := Settings{
		Program:    &url.URL{Scheme: "http", Host: reader.Endpoint("PROGRAM_ADDRESS")},
		Paths:      map[string]*url.URL{},
		Callers:    strings.Split(reader.Text("PROGRAM_CALLERS"), ","),
		HealthPath: reader.Text("PROGRAM_HEALTH"),
		Reaches:    map[string]*url.URL{},
		InFlight:   reader.Number("PROGRAM_IN_FLIGHT", 64, 1, 1024),
		BodyLimit:  int64(reader.Number("PROGRAM_BODY_MB", 64, 1, 1024)) << 20,
		Time:       reader.Duration("PROGRAM_TIME", 2*time.Minute, time.Second, time.Hour),
	}
	for _, each := range list(reader, "PROGRAM_PATHS") {
		// An entry without an address gives an empty one, which the companion does not accept.
		path, address, _ := strings.Cut(each, "=")
		settings.Paths[path] = &url.URL{Scheme: "http", Host: address}
	}
	for _, workload := range list(reader, "PROGRAM_REACHES") {
		// Address has a fault for every text that cannot be read.
		address, _ := url.Parse(reader.Address(strings.ToUpper(strings.ReplaceAll(workload, "-", "_")) + "_ADDRESS"))
		settings.Reaches[workload] = address
	}
	if len(settings.Reaches) > 0 {
		settings.Outbound = reader.Endpoint("PROGRAM_OUTBOUND_LISTEN")
	}
	if reader.Optional("DATABASE_ADDRESS", "") != "" {
		settings.Database = reader.Endpoint("PROGRAM_DATABASE_LISTEN")
	}
	return settings
}

// list returns the entries of an optional setting, which are separated by commas.
func list(reader *config.Reader, name string) []string {
	text := reader.Optional(name, "")
	if text == "" {
		return nil
	}
	return strings.Split(text, ",")
}
