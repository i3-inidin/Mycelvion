// Package config reads what the operator decides for K02: the settings of the unit from its
// environment, and the configuration of the installation from one document (K02 LLD 7.3; contract
// k02.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

//go:embed generated/k02.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Configuration is the configuration of the installation.
type Configuration struct {
	Areas       []wire.Area  `json:"areas"`
	Connections []Connection `json:"connections"`
}

// Connection is a connection to an IDM of the customer.
type Connection struct {
	ID     string        `json:"id"`
	Issuer string        `json:"issuer"`
	Areas  []AreaOfGroup `json:"areas"`
}

// AreaOfGroup makes the members of a group members of an area.
type AreaOfGroup struct {
	Group string    `json:"group"`
	Area  wire.Area `json:"area"`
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
	var read Configuration
	if err := json.Unmarshal(text, &read); err != nil {
		return Configuration{}, fmt.Errorf("read document: %w", err)
	}
	names, issuers := map[string]bool{}, map[string]bool{}
	for _, connection := range read.Connections {
		if names[connection.ID] || issuers[connection.Issuer] {
			return Configuration{}, errors.New("two connections have the same id or the same issuer")
		}
		names[connection.ID], issuers[connection.Issuer] = true, true
	}
	_, err := read.DirectoryAreas()
	return read, err
}

// DirectoryAreas returns the rules by which people belong to areas.
func (c Configuration) DirectoryAreas() (directory.Areas, error) {
	var groups []directory.AreaOfGroup
	for _, connection := range c.Connections {
		for _, each := range connection.Areas {
			groups = append(groups, directory.AreaOfGroup{
				Issuer: connection.Issuer, Group: each.Group, Area: each.Area,
			})
		}
	}
	return directory.NewAreas(c.Areas, groups)
}
