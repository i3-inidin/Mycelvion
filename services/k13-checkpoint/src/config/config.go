// Package config reads what the operator has decided for this unit: the configuration of K13 in the
// installation, one document (contract k13.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/adapters/authorities"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

// interval is the time between two time stamps when the operator has not chosen another one.
const interval = 15 * time.Minute

//go:embed generated/k13.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Configuration is what the operator has decided.
type Configuration struct {
	Stamps Stamps
	// Known are the checkpoints that were kept outside of the installation (K13 LLD 6.1). Their time stamps
	// are checked, their signatures are not.
	Known []checkpoints.Known
}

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
	Known      []known     `json:"known_checkpoints"`
}

type timeStamps struct {
	Authorities []struct {
		Address     string `json:"address"`
		TrustAnchor string `json:"trust_anchor"`
	} `json:"authorities"`
	Certificates    string `json:"certificates"`
	IntervalMinutes int    `json:"interval_minutes"`
}

// known is Checkpoint in k13.checkpoints.v1.
type known struct {
	Note     string         `json:"note"`
	Epoch    uint64         `json:"epoch"`
	Size     uint64         `json:"size"`
	Root     wire.Hash      `json:"root"`
	Created  wire.Timestamp `json:"created"`
	Token    []byte         `json:"timestamp_token"`
	Provider string         `json:"timestamp_provider"`
}

// Read returns the configuration from the file that the settings name.
func Read(settings *config.Reader) (Configuration, error) {
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return Configuration{}, err
	}
	read, err := Parse(text)
	if err != nil {
		return Configuration{}, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// Parse reads a configuration and checks it against the contract and what a schema cannot say.
func Parse(text []byte) (Configuration, error) {
	if err := document.CheckDocument(text); err != nil {
		return Configuration{}, err
	}
	var read configuration
	if err := json.Unmarshal(text, &read); err != nil {
		return Configuration{}, fmt.Errorf("read document: %w", err)
	}
	made := Configuration{Stamps: Stamps{Interval: interval}}
	if read.TimeStamps != nil {
		var err error
		if made.Stamps, err = read.TimeStamps.chosen(); err != nil {
			return Configuration{}, err
		}
	}
	for _, each := range read.Known {
		checked, err := each.checked(made.Stamps.Trusted)
		if err != nil {
			return Configuration{}, fmt.Errorf("known checkpoint of size %d: %w", each.Size, err)
		}
		made.Known = append(made.Known, checked)
	}
	return made, nil
}

// checked returns a checkpoint that was kept outside, with the time of its time stamp.
func (k known) checked(trusted *timestamp.Authorities) (checkpoints.Known, error) {
	of := checkpoints.Tree{Epoch: k.Epoch, Size: k.Size, Root: k.Root}
	made := checkpoints.Known{
		Signed:   checkpoints.Signed{Tree: of, Note: []byte(k.Note), Created: k.Created},
		Provider: k.Provider, Token: k.Token,
	}
	if k.Token == nil {
		return made, nil
	}
	if trusted == nil {
		return checkpoints.Known{}, errors.New("its time stamp cannot be checked without time_stamps.certificates")
	}
	stamp, err := timestamp.Open(k.Token, made.Note, trusted)
	if err != nil {
		return checkpoints.Known{}, err
	}
	made.Stamped = wire.At(stamp.Time)
	return made, nil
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
