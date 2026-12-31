// Package setup reads what the installation is set up to do, for the fact sheet: the catalogues of K03, the
// providers and models of K10 and the registry of holders (K17 LLD 4.2).
package setup

import (
	"context"
	_ "embed"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/facts"
)

const (
	// timeout bounds an answer of K10.
	timeout = 5 * time.Second
	// withdrawn is the state of a provider or a model that nobody uses any more.
	withdrawn = "withdrawn"
)

//go:embed generated/k10.model.v1.json
var text []byte

// Contract is k10.model.v1.
var Contract = contract.MustLoad(text)

// Provider describes K10.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k10", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Setup reads the configuration on the account of K17. Nobody needs a right for that: it names no person.
type Setup struct {
	rules   *client.Client
	models  *client.Client
	contact string
}

// New returns the configuration as K03 and K10 have it, with the contact that the operator has set.
func New(rules, models *client.Client, contact string) *Setup { return &Setup{rules, models, contact} }

// Read returns a sheet that has only what the sources say.
func (s *Setup) Read(ctx context.Context) (facts.Sheet, error) {
	classes, records, err := s.catalogues(ctx)
	if err != nil {
		return facts.Sheet{}, err
	}
	providers, err := s.providers(ctx)
	if err != nil {
		return facts.Sheet{}, err
	}
	return facts.Sheet{
		Contact: s.contact, DataClasses: classes, Purposes: records, Providers: providers, Holders: places(),
	}, nil
}

// catalogues returns the data classes and the purposes of K03.
func (s *Setup) catalogues(ctx context.Context) ([]facts.DataClass, []facts.Record, error) {
	var catalogue struct {
		DataClasses []facts.DataClass `json:"data_classes"`
		Purposes    []struct {
			ID            string   `json:"id"`
			Description   string   `json:"description"`
			AgentsAllowed bool     `json:"agents_allowed"`
			LegalBasis    string   `json:"legal_basis"`
			DataClasses   []string `json:"data_classes"`
			RetentionDays *int     `json:"retention_days"`
		} `json:"purposes"`
	}
	if err := ask(ctx, s.rules, "getCatalogues", "system.catalogues", &catalogue); err != nil {
		return nil, nil, err
	}
	records := make([]facts.Record, len(catalogue.Purposes))
	for index, each := range catalogue.Purposes {
		records[index] = facts.Record{
			Purpose: each.ID, Description: each.Description, AgentsAllowed: each.AgentsAllowed,
			LegalBasis: each.LegalBasis, DataClasses: each.DataClasses, RetentionDays: each.RetentionDays,
		}
	}
	return catalogue.DataClasses, records, nil
}

// providers returns the providers of K10 with their models, without those that are withdrawn.
func (s *Setup) providers(ctx context.Context) ([]facts.Provider, error) {
	var providers []struct {
		ID            string `json:"id"`
		Family        string `json:"family"`
		Location      string `json:"location"`
		NoTraining    *bool  `json:"no_training"`
		RetentionDays *int   `json:"retention_days"`
		State         string `json:"state"`
	}
	var models []struct {
		ID           string   `json:"id"`
		Provider     string   `json:"provider"`
		State        string   `json:"state"`
		Capabilities []string `json:"capabilities"`
		DataClasses  []string `json:"data_classes_proposed"`
	}
	const purpose = "system.model-catalogue"
	if err := ask(ctx, s.models, "listProviders", purpose, &providers); err != nil {
		return nil, err
	}
	if err := ask(ctx, s.models, "listModels", purpose, &models); err != nil {
		return nil, err
	}
	var found []facts.Provider
	for _, each := range providers {
		if each.State == withdrawn {
			continue
		}
		made := facts.Provider{
			ID: each.ID, Family: each.Family, Location: each.Location, NoTraining: each.NoTraining,
			RetentionDays: each.RetentionDays,
		}
		for _, model := range models {
			if model.Provider == each.ID && model.State != withdrawn {
				made.Models = append(made.Models, facts.Model{
					ID: model.ID, State: model.State, Capabilities: model.Capabilities, DataClasses: model.DataClasses,
				})
			}
		}
		found = append(found, made)
	}
	return found, nil
}

// places returns where the platform keeps data about people. For a component that nobody asks in an erasure
// the registry says why.
func places() []facts.Place {
	var found []facts.Place
	for _, each := range holders.All() {
		found = append(found, facts.Place{Component: each.Component, Holds: each.Holds, Erasure: each.Erasure})
	}
	for _, each := range holders.NotAsked() {
		found = append(found, facts.Place{Component: each.Component, Holds: each.Holds, Erasure: each.Reason})
	}
	return found
}

// ask reads one catalogue on the account of K17, in the run of the comparison.
func ask(ctx context.Context, calls *client.Client, operation, purpose string, answer any) error {
	call, _ := callctx.From(ctx)
	call.Purpose = purpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	_, err := calls.Call(ctx, operation, client.Input{}, answer)
	return err
}
