// Package facts says what an installation is set up to do: the fact sheet for everybody who uses it, and
// the records of processing of the controller (K17 LLD 4.2). Both come from the configuration. They name no
// person and say nothing about how anybody uses the platform.
package facts

import (
	"cmp"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// LongestContact is the number of characters that a contact can have.
const LongestContact = 500

// Sheet is the fact sheet as k17.privacy.v1 has it, without its hash and its times.
type Sheet struct {
	// Contact is whom people can ask; empty if the operator has named nobody.
	Contact    string      `json:"contact,omitzero"`
	Statements []Statement `json:"statements"`
	Purposes   []Record    `json:"purposes"`
	// DataClasses go from the lowest to the highest.
	DataClasses []DataClass `json:"data_classes"`
	Providers   []Provider  `json:"providers"`
	Holders     []Place     `json:"holders"`
}

// Published is a sheet with its hash, since when it reads this way and when it was last compared with the
// configuration.
type Published struct {
	Hash    wire.Hash      `json:"hash"`
	Changed wire.Timestamp `json:"changed"`
	Checked wire.Timestamp `json:"checked"`
	Sheet
}

// DataClass is a data class in the catalogue of K03.
type DataClass struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

// Record says for one purpose what the controller has to know (GDPR Art. 30).
type Record struct {
	Purpose       string      `json:"purpose"`
	Description   string      `json:"description"`
	AgentsAllowed bool        `json:"agents_allowed"`
	LegalBasis    string      `json:"legal_basis"`
	DataClasses   []string    `json:"data_classes"`
	Recipients    []Recipient `json:"recipients"`
	// RetentionDays is nil if the catalogue does not say how long the data is kept.
	RetentionDays *int `json:"retention_days,omitzero"`
}

// Recipient is a provider that can get data for a purpose.
type Recipient struct {
	Provider string `json:"provider"`
	Location string `json:"location"`
}

// Provider is a provider of models. What the catalogue of K10 does not say about it is nil.
type Provider struct {
	ID            string   `json:"id"`
	Family        string   `json:"family"`
	Location      string   `json:"location"`
	NoTraining    *bool    `json:"no_training,omitzero"`
	RetentionDays *int     `json:"retention_days,omitzero"`
	DataClasses   []string `json:"data_classes"`
	Models        []Model  `json:"models"`
}

// Model is a model with the data classes it may receive at most.
type Model struct {
	ID           string   `json:"id"`
	State        string   `json:"state"`
	Capabilities []string `json:"capabilities"`
	DataClasses  []string `json:"data_classes"`
}

// Place is a component that keeps data about people, with what an erasure does there.
type Place struct {
	Component string `json:"component"`
	Holds     string `json:"holds"`
	Erasure   string `json:"erasure"`
}

// Make completes a sheet that has what the catalogues and the registry say. It adds what is true for every
// installation, which data each provider may receive, and which providers can get data for a purpose. The
// same configuration always makes the same sheet, in whatever order providers and models come.
func Make(from Sheet) Sheet {
	made := from
	made.Statements = slices.Clone(statements)
	made.Providers = make([]Provider, len(from.Providers))
	for index, each := range from.Providers {
		made.Providers[index] = made.provider(each)
	}
	slices.SortFunc(made.Providers, func(a, b Provider) int { return strings.Compare(a.ID, b.ID) })
	made.Purposes = slices.Clone(from.Purposes)
	for index := range made.Purposes {
		record := &made.Purposes[index]
		record.DataClasses = made.ordered(record.DataClasses)
		record.Recipients = made.recipients(record.DataClasses)
	}
	return made
}

// Content returns the canonical form of the sheet, whose hash the evidence chain and the event name.
func (s Sheet) Content() ([]byte, error) { return wire.Canonical(s) }

// provider returns a provider with everything that its models together may receive.
func (s Sheet) provider(from Provider) Provider {
	made, classes := from, []string{}
	made.Models = make([]Model, len(from.Models))
	for index, each := range from.Models {
		classes = append(classes, each.DataClasses...)
		each.Capabilities = slices.Sorted(slices.Values(each.Capabilities))
		each.DataClasses = s.ordered(each.DataClasses)
		made.Models[index] = each
	}
	slices.SortFunc(made.Models, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
	made.DataClasses = s.ordered(classes)
	return made
}

// ordered returns data classes once each, from the lowest to the highest. One that the catalogue does not
// know comes last instead of getting lost.
func (s Sheet) ordered(classes []string) []string {
	rank := func(class string) int {
		place := slices.IndexFunc(s.DataClasses, func(each DataClass) bool { return each.ID == class })
		if place < 0 {
			return len(s.DataClasses)
		}
		return place
	}
	sorted := slices.SortedFunc(slices.Values(classes), func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a, b))
	})
	return slices.Compact(sorted)
}

// recipients returns the providers with a model that may receive at least one of the data classes.
func (s Sheet) recipients(classes []string) []Recipient {
	found := []Recipient{}
	for _, each := range s.Providers {
		shared := func(class string) bool { return slices.Contains(classes, class) }
		if slices.ContainsFunc(each.DataClasses, shared) {
			found = append(found, Recipient{Provider: each.ID, Location: each.Location})
		}
	}
	return found
}
