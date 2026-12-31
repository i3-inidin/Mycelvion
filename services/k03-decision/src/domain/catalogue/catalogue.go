// Package catalogue holds the purposes K03 decides with, and the catalogues every component reads
// (K03 LLD 6; contract k03.catalogues.v1). They are part of the program, so the signature of the
// release covers them.
package catalogue

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
)

//go:embed generated/k03.catalogues.v1.json
var shippedText []byte

// The paths of the platform (HLD 5).
const (
	pathKnowledge  = "f"
	pathWork       = "w"
	pathAction     = "h"
	pathExperience = "l"
)

// Catalogues are the catalogues in force.
type Catalogues struct {
	// Text is their content as every component reads it.
	Text jsontext.Value

	purposes map[string]Purpose
	patterns []pattern
}

// Purpose is what a question can be asked for.
type Purpose struct {
	ID            string   `json:"id"`
	Paths         []string `json:"paths"`
	DataClasses   []string `json:"data_classes"`
	AgentsAllowed bool     `json:"agents_allowed"`
}

// ReadShipped reads the catalogues that are built into the program.
func ReadShipped() (*Catalogues, error) {
	var document struct {
		Content jsontext.Value `json:"content"`
	}
	if err := json.Unmarshal(shippedText, &document); err != nil {
		return nil, fmt.Errorf("read catalogues: %w", err)
	}
	var content struct {
		Purposes []Purpose `json:"purposes"`
		Patterns []pattern `json:"scope_patterns"`
		Forms    []pattern `json:"package_scope_patterns"`
	}
	if err := json.Unmarshal(document.Content, &content); err != nil {
		return nil, fmt.Errorf("read purposes and scope patterns: %w", err)
	}
	if len(content.Purposes) == 0 || len(content.Patterns) == 0 {
		return nil, errors.New("the catalogues have no purpose or no scope pattern")
	}
	found := &Catalogues{
		Text: document.Content, purposes: map[string]Purpose{},
		// The names of the product come first, because the forms of packages fit many of them.
		patterns: append(content.Patterns, content.Forms...),
	}
	for _, purpose := range content.Purposes {
		if _, twice := found.purposes[purpose.ID]; twice || purpose.ID == "" || len(purpose.Paths) == 0 {
			return nil, fmt.Errorf("purpose %q is there twice or has no path", purpose.ID)
		}
		found.purposes[purpose.ID] = purpose
	}
	return found, nil
}

// Purpose returns a purpose by its ID. The purposes of components on their own account, system.*, are
// none: they say nothing about what a person may do.
func (c *Catalogues) Purpose(id string) (Purpose, bool) {
	purpose, known := c.purposes[id]
	return purpose, known
}

// Path returns the path the rules see when a component asks under this purpose (K03 LLD 2.1). The
// caller is the workload name in its certificate.
func (p Purpose) Path(caller string) string {
	component, _, _ := strings.Cut(caller, "-")
	wanted := pathKnowledge
	switch component {
	case "k11", "k19":
		// Even if the purpose does not have it: nothing may act under a purpose meant for reading.
		return pathAction
	case "k07":
		wanted = pathAction
	case "k12":
		wanted = pathExperience
	case "k02", "k04", "k14", "k17", "k18":
		wanted = pathWork
	}
	if slices.Contains(p.Paths, wanted) {
		return wanted
	}
	return p.Paths[0]
}
