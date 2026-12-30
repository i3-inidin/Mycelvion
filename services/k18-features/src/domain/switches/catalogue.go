// What a release ships: the features that have a switch, and the rules that have none.

package switches

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

//go:embed generated/k18.feature-catalogue.v1.json
var shipped []byte

// Feature is a feature that the operator switches on and off in every area.
type Feature struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Stage int    `json:"stage"`
	// EnforcedBy names the components that do not do what a feature that is off is about.
	EnforcedBy    []string `json:"enforced_by"`
	EffectWhenOff string   `json:"effect_when_off"`
	// LegalPoints are information for the operator, no advice and no gate.
	LegalPoints []string `json:"legal_points"`
}

// HardLimit is a rule without a switch.
type HardLimit struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Rule string `json:"rule"`
}

// Catalogue is the list of a release (contract k18.feature-catalogue.v1).
type Catalogue struct {
	Version    string
	Features   []Feature
	HardLimits []HardLimit
}

// Shipped returns the catalogue of this release.
func Shipped() (*Catalogue, error) {
	return Read(shipped)
}

// Read reads a catalogue. K18 adds every feature off (ADR-0028), so one with another default is a
// mistake of the release and no wish that K18 passes over in silence.
func Read(text []byte) (*Catalogue, error) {
	var file struct {
		Version string `json:"version"`
		Content struct {
			Features []struct {
				Feature

				Default State `json:"default"`
			} `json:"features"`
			HardLimits []HardLimit `json:"hard_limits"`
		} `json:"content"`
	}
	if err := json.Unmarshal(text, &file); err != nil {
		return nil, fmt.Errorf("feature catalogue: %w", err)
	}
	if _, err := numbers(file.Version); err != nil {
		return nil, err
	}
	catalogue := &Catalogue{Version: file.Version, HardLimits: file.Content.HardLimits}
	for index := range catalogue.HardLimits {
		catalogue.HardLimits[index].Rule = strings.TrimSpace(catalogue.HardLimits[index].Rule)
	}
	for _, each := range file.Content.Features {
		if each.Default != Off {
			return nil, fmt.Errorf("feature %s of the catalogue is not off by default", each.ID)
		}
		each.EffectWhenOff = strings.TrimSpace(each.EffectWhenOff)
		catalogue.Features = append(catalogue.Features, each.Feature)
	}
	return catalogue, nil
}

// Feature returns the feature with an identifier. What is not in the catalogue does not exist, and a
// hard limit is no feature.
func (c *Catalogue) Feature(id string) (Feature, bool) {
	index := slices.IndexFunc(c.Features, func(feature Feature) bool { return feature.ID == id })
	if index < 0 {
		return Feature{}, false
	}
	return c.Features[index], true
}

// Names returns the identifiers of all features.
func (c *Catalogue) Names() []string {
	names := make([]string, len(c.Features))
	for index, feature := range c.Features {
		names[index] = feature.ID
	}
	return names
}

// EnforcedBy returns the identifiers of the features that a component enforces, given by its number.
func (c *Catalogue) EnforcedBy(component string) []string {
	var names []string
	for _, feature := range c.Features {
		if slices.Contains(feature.EnforcedBy, component) {
			names = append(names, feature.ID)
		}
	}
	return names
}

// olderThan reports whether the catalogue comes from an older release than a version of it. Every
// version is newer than none.
func (c *Catalogue) olderThan(version string) (bool, error) {
	own, err := numbers(c.Version)
	if err != nil {
		return false, err
	}
	if version == "" {
		return false, nil
	}
	other, err := numbers(version)
	return slices.Compare(own, other) < 0, err
}

// numbers returns the parts of a version such as 0.4.0.
func numbers(version string) ([]int, error) {
	parts := strings.Split(version, ".")
	read := make([]int, len(parts))
	for index, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("version %.40q of the feature catalogue: %w", version, err)
		}
		read[index] = number
	}
	return read, nil
}
