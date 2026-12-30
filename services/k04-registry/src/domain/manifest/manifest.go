// Package manifest reads what a version of an entry says about itself, and refuses what the platform
// does not let anything declare (K04 LLD 2.1 and 3; contract k04.manifest.v1).
package manifest

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

//go:embed generated/k04.manifest.v1.json
var text []byte

// document is the contract k04.manifest.v1.
var document = contract.MustLoad(text)

// allowed is what an agent or a tool may do with data about other people. Whatever else the contract
// names is there to be refused: no setting allows it (ADR-0026).
var allowed = []string{"availability", "absence", "working_time", "stated_wishes"}

// productPrefixes begin the action types that the product ships; no package has them (contract
// k11.action-package.v1).
var productPrefixes = []string{"mail", "file", "calendar", "ticket", "workflow", "payment", "skill"}

// skill is the form of SKILL.md: name and description between two lines, then the instructions.
var skill = regexp.MustCompile(`^---\nname: ([a-z0-9-]+)\ndescription: [^\n]*[^\s][^\n]*\n---\n(?s:.*)[^\s]`)

// Fault says what is wrong with a manifest.
type Fault struct {
	// AboutPeople says that the manifest declares something that nothing may do with data about people.
	AboutPeople bool
	Detail      string
}

// Error implements error.
func (f *Fault) Error() string { return f.Detail }

// Manifest is what the registry itself needs of a manifest. The rest is for the components that run
// what it describes.
type Manifest struct {
	// Name, Version and Purpose are what a workflow says about itself, and a skill has a name. The
	// others leave that to their entry.
	Name    string `json:"name"`
	Version string `json:"version"`
	Purpose string `json:"purpose"`

	DataClasses    []string `json:"data_classes"`
	Organisational bool     `json:"organisational"`
	PeopleRelated  bool     `json:"people_related"`

	// These are only checked.
	DataClass   string           `json:"data_class"`
	AboutPeople []string         `json:"about_people"`
	Body        string           `json:"body"`
	Package     *actionTypeGroup `json:"package"`
}

// actionTypeGroup is what an installation adds to the action types of the product (k11.action-package.v1).
type actionTypeGroup struct {
	Namespace   string                    `json:"namespace"`
	Types       map[string]jsontext.Value `json:"types"`
	TargetKinds []struct {
		Kind      string `json:"kind"`
		DataClass string `json:"data_class"`
	} `json:"target_kinds"`
	ScopePatterns []string `json:"scope_patterns"`
}

// Read checks a manifest and returns what the registry needs of it. Every error about its content is a
// Fault.
func Read(kind, origin string, content jsontext.Value) (Manifest, error) {
	whole, err := json.Marshal(map[string]any{"kind": kind, "origin": origin, "manifest": content})
	if err != nil {
		return Manifest{}, &Fault{Detail: "the manifest is not valid JSON"}
	}
	if err := document.CheckDocument(whole); err != nil {
		var fault *contract.Fault
		if errors.As(err, &fault) {
			return Manifest{}, &Fault{Detail: fault.Error()}
		}
		return Manifest{}, err
	}
	var found Manifest
	if err := json.Unmarshal(content, &found); err != nil {
		return Manifest{}, &Fault{Detail: "the manifest cannot be read"}
	}
	for _, use := range found.AboutPeople {
		if !slices.Contains(allowed, use) {
			return Manifest{}, &Fault{AboutPeople: true, Detail: "about_people: nothing on the platform may do " + use}
		}
	}
	return found.of(kind)
}

// of checks what the schema cannot say about a kind.
func (m Manifest) of(kind string) (Manifest, error) {
	switch kind {
	case "workflow":
		return m, nil
	case "skill":
		parts := skill.FindStringSubmatch(m.Body)
		if parts == nil {
			return Manifest{}, &Fault{Detail: "body: SKILL.md begins with name and description between two lines ---"}
		}
		m.Name = parts[1]
		return m, nil
	case "knowledge_space":
		m.DataClasses = []string{m.DataClass}
	case "model":
		// This is the version of its provider.
		m.Version = ""
	case "app":
		if m.Package != nil {
			for _, target := range m.Package.TargetKinds {
				m.DataClasses = append(m.DataClasses, target.DataClass)
			}
			return m, m.Package.check()
		}
	}
	return m, nil
}

// check refuses a package that reaches into the names of others.
func (g *actionTypeGroup) check() error {
	if slices.Contains(productPrefixes, g.Namespace) {
		return &Fault{Detail: "package: the namespace " + g.Namespace + " belongs to the product"}
	}
	names := slices.Clone(g.ScopePatterns)
	for name := range g.Types {
		names = append(names, name)
	}
	for _, target := range g.TargetKinds {
		names = append(names, target.Kind)
	}
	for _, name := range names {
		if !strings.HasPrefix(name, g.Namespace+".") {
			return &Fault{Detail: "package: " + name + " is outside of the namespace " + g.Namespace}
		}
	}
	return nil
}
