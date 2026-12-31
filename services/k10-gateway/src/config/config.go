// Package config reads the settings of the gateway from the environment, and what the operator has
// decided for K10 in the installation from one document (contract k10.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"regexp"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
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
	// languages it has to look for them. MaskingPatterns find what it cannot know.
	MaskingAddress   string
	MaskingLanguages []string
	MaskingPatterns  []masking.Pattern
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
	if err := read.decide(text); err != nil {
		return Config{}, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// decide takes over what the operator has decided about masking.
func (c *Config) decide(text []byte) error {
	if err := document.CheckDocument(text); err != nil {
		return err
	}
	var read struct {
		Masking struct {
			Languages []string `json:"languages"`
			Patterns  []struct {
				Name    string    `json:"name"`
				Area    wire.Area `json:"area"`
				Pattern string    `json:"pattern"`
			} `json:"patterns"`
		} `json:"masking"`
	}
	if err := json.Unmarshal(text, &read); err != nil {
		return fmt.Errorf("read document: %w", err)
	}
	if c.MaskingLanguages = read.Masking.Languages; len(c.MaskingLanguages) == 0 {
		c.MaskingLanguages = []string{"de", "en"}
	}
	for _, each := range read.Masking.Patterns {
		form, err := regexp.Compile(each.Pattern)
		if err != nil {
			return fmt.Errorf("the pattern %q: %w", each.Name, err)
		}
		c.MaskingPatterns = append(c.MaskingPatterns, masking.Pattern{Area: each.Area, Form: form})
	}
	return nil
}
