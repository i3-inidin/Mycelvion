// Package config reads what the operator decides for K21: the rules by which it reacts, and until when
// something has to be done (K21 LLD 2.1 and 2.3; contract k21.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

var (
	//go:embed generated/k21.configuration.v1.json
	configurationText []byte
	// productText has the rules and times of the product in the form of a configuration. An installation
	// says only what it wants to have otherwise.
	//go:embed product.json
	productText []byte
)

// form is the contract of the configuration.
var form = contract.MustLoad(configurationText)

// Configuration is what counts in this installation.
type Configuration struct {
	// Rules are those of the product and of the installation, by their ID.
	Rules []rules.Setting
	// Grouping is the time after its last signal in which an incident takes further ones.
	Grouping time.Duration
	// Revalidation is the time in which K04 has to block an agent.
	Revalidation time.Duration
	Deadlines    Deadlines
}

// Deadlines says until when something has to be done.
type Deadlines struct {
	// Acknowledge has no entry for a severity whose incidents nobody has to acknowledge.
	Acknowledge map[rules.Severity]time.Duration
	// ResolveExecution begins with an execution without a certain outcome.
	ResolveExecution time.Duration
	// RenewAdmission is the time before the last day of an admission.
	RenewAdmission time.Duration
	// ConfirmRevalidation begins with a passed revalidation.
	ConfirmRevalidation time.Duration
}

// document is the form in which product and installation write a configuration.
type document struct {
	Rules               []rules.Setting `json:"rules"`
	GroupingHours       int             `json:"grouping_hours"`
	RevalidationMinutes int             `json:"revalidation_minutes"`
	Obligations         struct {
		AcknowledgeHours         map[rules.Severity]int `json:"acknowledge_hours"`
		ResolveExecutionHours    int                    `json:"resolve_execution_hours"`
		RenewAdmissionDays       int                    `json:"renew_admission_days"`
		ConfirmRevalidationHours int                    `json:"confirm_revalidation_hours"`
	} `json:"obligations"`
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

// Parse reads the configuration of an installation. What it leaves out has the value of the product.
func Parse(text []byte) (Configuration, error) {
	var read document
	if err := read.add(productText); err != nil {
		return Configuration{}, fmt.Errorf("values of the product: %w", err)
	}
	product := read.Rules
	read.Rules = nil
	if err := read.add(text); err != nil {
		return Configuration{}, err
	}
	merged, err := rules.Merge(product, read.Rules)
	if err != nil {
		return Configuration{}, err
	}
	return read.configuration(merged), nil
}

// add takes over what a document says and keeps the rest.
func (d *document) add(text []byte) error {
	if err := form.CheckDocument(text); err != nil {
		return err
	}
	if err := json.Unmarshal(text, d); err != nil {
		return fmt.Errorf("read document: %w", err)
	}
	return nil
}

// configuration returns the document with its numbers as times.
func (d *document) configuration(merged []rules.Setting) Configuration {
	set := d.Obligations
	acknowledge := make(map[rules.Severity]time.Duration, len(set.AcknowledgeHours))
	for severity, count := range set.AcknowledgeHours {
		acknowledge[severity] = hours(count)
	}
	return Configuration{
		Rules: merged, Grouping: hours(d.GroupingHours),
		Revalidation: time.Duration(d.RevalidationMinutes) * time.Minute,
		Deadlines: Deadlines{
			Acknowledge: acknowledge, ResolveExecution: hours(set.ResolveExecutionHours),
			RenewAdmission:      hours(24 * set.RenewAdmissionDays),
			ConfirmRevalidation: hours(set.ConfirmRevalidationHours),
		},
	}
}

// hours returns a number of hours as a time.
func hours(count int) time.Duration { return time.Duration(count) * time.Hour }
