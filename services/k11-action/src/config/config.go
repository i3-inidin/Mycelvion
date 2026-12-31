// Package config reads what the operator decides for K11: the domains of the organisation, the tools
// and the targets, from one document (K11 LLD 2.5; contract k11.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

//go:embed generated/k11.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Read returns the configuration from the file that the settings name.
func Read(settings *config.Reader) (*installation.Installation, error) {
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return nil, err
	}
	read, err := Parse(text)
	if err != nil {
		return nil, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// Parse reads a configuration and checks it against the contract and what a schema cannot say.
func Parse(text []byte) (*installation.Installation, error) {
	if err := document.CheckDocument(text); err != nil {
		return nil, err
	}
	var read struct {
		Domains []string              `json:"domains"`
		Tools   []installation.Tool   `json:"tools"`
		Targets []installation.Target `json:"targets"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	return installation.New(read.Domains, read.Tools, read.Targets)
}
