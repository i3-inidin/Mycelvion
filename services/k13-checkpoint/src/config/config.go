// Package config reads the settings that only this unit has.
package config

import (
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// Stamps says where time stamps come from (K13 LLD 4.2).
type Stamps struct {
	// Addresses are those of the authorities, in the order in which they are asked. There may be none.
	Addresses []*url.URL
	// Trusted are the certificates that count. It is nil without an address.
	Trusted *timestamp.Authorities
	// Interval is the time between two time stamps.
	Interval time.Duration
}

// provider is how the evidence chain takes the name of a provider (short_text in k13.event-types.v1).
var provider = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{0,63}$`)

// Read reads the settings. What the reader finds itself is not part of the error; it reports that at the
// end of the start.
func Read(settings *config.Reader) (Stamps, error) {
	read := Stamps{Interval: settings.Duration("TIMESTAMP_INTERVAL", 15*time.Minute, 5*time.Minute, time.Hour)}
	for _, name := range []string{"TIMESTAMP_ADDRESS", "TIMESTAMP_SECOND_ADDRESS"} {
		text := settings.Optional(name, "")
		if text == "" {
			continue
		}
		address, err := url.Parse(text)
		if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.User != nil ||
			!provider.MatchString(address.Hostname()) {
			return Stamps{}, fmt.Errorf("%s is not an http or https address with a host name", name)
		}
		read.Addresses = append(read.Addresses, address)
	}
	if len(read.Addresses) == 0 {
		return read, nil
	}
	certificates := settings.File("TIMESTAMP_AUTHORITIES_FILE")
	if certificates == nil {
		return read, nil // the reader reports it
	}
	trusted, err := timestamp.ParseAuthorities(certificates)
	if err != nil {
		return Stamps{}, fmt.Errorf("TIMESTAMP_AUTHORITIES_FILE: %w", err)
	}
	read.Trusted = trusted
	return read, nil
}
