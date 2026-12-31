// Package catalogue keeps the catalogues of K03 at hand (K03 LLD 6; contract k03.catalogues.v1): the
// data classes with the age their indexed rights may have (ADR-0035), the data classes that belong to
// the sensitivity labels of a source, the purposes, and what the scope of a delegation can be about. An
// installation can have more of them than the product ships, so a component follows them and has no copy
// of its own.
package catalogue

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// withoutLabel is the member of the label mapping that is no label system.
const withoutLabel = "default_without_label"

// LiveCheck says whether the source is asked before a hit is released.
type LiveCheck string

// The rules of ADR-0035.
const (
	Never         LiveCheck = "never"
	WhenAvailable LiveCheck = "when_available"
	Required      LiveCheck = "required"
	LiveOnly      LiveCheck = "live_only"
)

// Class is a data class.
type Class struct {
	ID string `json:"id"`
	// Rank orders the classes; a higher one needs more protection.
	Rank int `json:"rank"`
	// Description says what belongs to the class, for people and for models that judge a text.
	Description string `json:"description"`
	// MaxRightsAge is how old rights may be that were taken over from a source; zero with LiveOnly.
	MaxRightsAge wire.Duration `json:"max_rights_age"`
	LiveCheck    LiveCheck     `json:"live_check"`
}

// Purpose is what data can be used for.
type Purpose struct {
	ID string `json:"id"`
	// DataClasses are those that the purpose allows.
	DataClasses []string `json:"data_classes"`
	// Paths are the ways through the platform that the purpose has: f, w, h or l (K03 LLD 2.1).
	Paths         []string `json:"paths"`
	AgentsAllowed bool     `json:"agents_allowed"`
}

// Catalogue is what K03 published at one time.
type Catalogue struct {
	Version string

	purposes   map[string]Purpose
	classes    map[string]Class
	labels     map[string]map[string]string
	unlabelled string
	patterns   []pattern
}

// Read decodes the catalogues as K03 sends them. A label or default that leads to an unknown class is
// an error, so that later nobody has to guess.
func Read(text []byte) (*Catalogue, error) {
	var content struct {
		Version  string                    `json:"version"`
		Purposes []Purpose                 `json:"purposes"`
		Classes  []Class                   `json:"data_classes"`
		Labels   map[string]jsontext.Value `json:"label_mapping"`
		Patterns []pattern                 `json:"scope_patterns"`
	}
	if err := json.Unmarshal(text, &content); err != nil {
		return nil, fmt.Errorf("catalogues of k03: %w", err)
	}
	read := &Catalogue{
		Version: content.Version, purposes: map[string]Purpose{}, classes: map[string]Class{},
		labels: map[string]map[string]string{}, patterns: content.Patterns,
	}
	for _, purpose := range content.Purposes {
		read.purposes[purpose.ID] = purpose
	}
	for _, class := range content.Classes {
		read.classes[class.ID] = class
	}
	for system, value := range content.Labels {
		into := any(&read.unlabelled)
		mapping := map[string]string{}
		if system != withoutLabel {
			read.labels[system], into = mapping, &mapping
		}
		if err := json.Unmarshal(value, into); err != nil {
			return nil, fmt.Errorf("labels %s in the catalogues of k03: %w", system, err)
		}
		for label, class := range mapping {
			if _, known := read.classes[class]; !known {
				return nil, fmt.Errorf("label %s of %s leads to the unknown data class %s", label, system, class)
			}
		}
	}
	if _, known := read.classes[read.unlabelled]; !known {
		return nil, fmt.Errorf("content without a label gets the unknown data class %q", read.unlabelled)
	}
	return read, nil
}

// Purpose returns a purpose. Those of components on their own account, system.*, are none, because no
// person and no agent can have them.
func (c *Catalogue) Purpose(id string) (Purpose, bool) {
	purpose, known := c.purposes[id]
	return purpose, known
}

// Class returns a data class.
func (c *Catalogue) Class(id string) (Class, bool) {
	class, known := c.classes[id]
	return class, known
}

// Classes returns all data classes, beginning with the one that needs the least protection.
func (c *Catalogue) Classes() []Class {
	return slices.SortedFunc(maps.Values(c.classes), func(a, b Class) int {
		return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.ID, b.ID))
	})
}

// Unlabelled returns the class of content without a label.
func (c *Catalogue) Unlabelled() Class {
	return c.classes[c.unlabelled]
}

// HasLabels reports whether there is a mapping for a system of labels, e.g. microsoft-purview.
func (c *Catalogue) HasLabels(system string) bool {
	_, known := c.labels[system]
	return known
}

// Labelled returns the class of a label. A label that the mapping does not have has no class.
func (c *Catalogue) Labelled(system, label string) (Class, bool) {
	class, known := c.classes[c.labels[system][label]]
	return class, known
}
