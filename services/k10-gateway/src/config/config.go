// Package config reads the settings of the gateway from the environment, and what the operator has
// decided for K10 in the installation from one document (contract k10.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

//go:embed generated/k10.configuration.v1.json
var configurationText []byte

// document is the contract of the configuration.
var document = contract.MustLoad(configurationText)

// Config are the settings besides those of every unit, of the trust kernel, of the database and of the
// event transport.
type Config struct {
	// FactsAddress is where K02 answers for its directory, RegistryAddress where K04 is.
	FactsAddress, RegistryAddress string
	// BudgetAddress is where K16 is, AdapterAddress where the unit is that calls the providers.
	BudgetAddress, AdapterAddress string
	// MaskingAddress is where the program is that finds personal data, and MaskingLanguages in which
	// languages it has to look for them.
	MaskingAddress   string
	MaskingLanguages []string
}

// Read reads the settings and the document that they name.
func Read(settings *config.Reader) (Config, error) {
	read := Config{
		RegistryAddress: settings.Address("K04_ADDRESS"), BudgetAddress: settings.Address("K16_ADDRESS"),
		AdapterAddress: settings.Address("K10_ADAPTER_ADDRESS"),
		MaskingAddress: settings.Address("K10_MASKING_ADDRESS"),
	}
	if settings.Optional("FACTS_ADDRESS", "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		read.FactsAddress = settings.Address("K02_ADDRESS")
	} else {
		read.FactsAddress = settings.Address("FACTS_ADDRESS")
	}
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return Config{}, err
	}
	var err error
	if read.MaskingLanguages, err = languagesOf(text); err != nil {
		return Config{}, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// languagesOf returns the languages of the texts in the installation.
func languagesOf(text []byte) ([]string, error) {
	if err := document.CheckDocument(text); err != nil {
		return nil, err
	}
	var read struct {
		Masking struct {
			Languages []string `json:"languages"`
		} `json:"masking"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		return nil, fmt.Errorf("read document: %w", err)
	}
	if len(read.Masking.Languages) == 0 {
		return []string{"de", "en"}, nil
	}
	return read.Masking.Languages, nil
}
