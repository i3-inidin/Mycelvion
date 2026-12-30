// Package config reads what the operator has decided for this unit: the configuration of K13 in the
// installation, one document (contract k13.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/adapters/authorities"
)

// interval is the time between two time stamps when the operator has not chosen another one.
const interval = 15 * time.Minute

//go:embed generated/k13.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Stamps says where time stamps come from (K13 LLD 4.2).
type Stamps struct {
	// Authorities are asked in this order. There may be none.
	Authorities []authorities.Authority
	// Trusted are the certificates that count for time stamps. It is nil without an authority.
	Trusted *timestamp.Authorities
	// Interval is the time between two time stamps.
	Interval time.Duration
}

// configuration is the document.
type configuration struct {
	TimeStamps *timeStamps `json:"time_stamps"`
}

type timeStamps struct {
	Authorities []struct {
		Address     string `json:"address"`
		TrustAnchor string `json:"trust_anchor"`
	} `json:"authorities"`
	Certificates    string `json:"certificates"`
	IntervalMinutes int    `json:"interval_minutes"`
}

// Read returns the configuration from the file that the settings name.
func Read(settings *config.Reader) (Stamps, error) {
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return Stamps{}, err
	}
	read, err := Parse(text)
	if err != nil {
		return Stamps{}, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// Parse reads a configuration and checks it against the contract and what a schema cannot say.
func Parse(text []byte) (Stamps, error) {
	if err := document.CheckDocument(text); err != nil {
		return Stamps{}, err
	}
	var read configuration
	if err := json.Unmarshal(text, &read); err != nil {
		return Stamps{}, fmt.Errorf("read document: %w", err)
	}
	if read.TimeStamps == nil {
		return Stamps{Interval: interval}, nil
	}
	return read.TimeStamps.chosen()
}

// chosen returns the decision of the operator, with the defaults of the contract.
func (s *timeStamps) chosen() (Stamps, error) {
	made := Stamps{Interval: interval}
	if s.IntervalMinutes != 0 {
		made.Interval = time.Duration(s.IntervalMinutes) * time.Minute
	}
	var err error
	if made.Trusted, err = timestamp.ParseAuthorities([]byte(s.Certificates)); err != nil {
		return Stamps{}, fmt.Errorf("certificates for time stamps: %w", err)
	}
	for _, each := range s.Authorities {
		address, err := url.Parse(each.Address)
		if err != nil {
			return Stamps{}, err
		}
		authority := authorities.Authority{Address: address}
		if each.TrustAnchor != "" {
			if authority.Anchor, err = timestamp.ParseCertificates([]byte(each.TrustAnchor)); err != nil {
				return Stamps{}, fmt.Errorf("trust anchor of %s: %w", address.Hostname(), err)
			}
		}
		made.Authorities = append(made.Authorities, authority)
	}
	return made, nil
}
