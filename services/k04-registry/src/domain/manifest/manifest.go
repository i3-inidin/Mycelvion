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

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

//go:embed generated/k04.manifest.v1.json
var text []byte

// document is the contract k04.manifest.v1.
var document = contract.MustLoad(text)

// allowed is what an agent or a tool may do with data about other people. Whatever else the contract
// names is there to be refused: no setting allows it (ADR-0026).
var allowed = []string{"availability", "absence", "working_time", "stated_wishes"}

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
	Name, Version, Purpose string
	// Namespace is that of the package of an application, if it has one.
	Namespace string
	// DataClasses are all that it names.
	DataClasses    []string
	Organisational bool
	PeopleRelated  bool
	// Limits are the widest that an admission can have.
	Limits limits.Limits
}

// content has the members of every kind that the registry looks at.
type content struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Purpose string `json:"purpose"`

	ActionTypes []string        `json:"action_types"`
	Tools       []string        `json:"tools"`
	Models      []string        `json:"models"`
	DataClasses []string        `json:"data_classes"`
	Autonomy    limits.Autonomy `json:"autonomy"`
	RuleOfTwo   []string        `json:"rule_of_two"`
	MaxRuntime  limits.Duration `json:"max_runtime"`
	MaxSteps    int             `json:"max_steps"`
	MaxSessions int             `json:"max_sessions"`

	Organisational bool     `json:"organisational"`
	PeopleRelated  bool     `json:"people_related"`
	AboutPeople    []string `json:"about_people"`

	ToolClass string `json:"tool_class"`
	Guardian  bool   `json:"guardian"`
	Outcome   struct {
		Guarantee string `json:"guarantee"`
	} `json:"outcome"`

	DataClass string           `json:"data_class"`
	Body      string           `json:"body"`
	Package   *actionTypeGroup `json:"package"`
}

// Read checks a manifest and returns what the registry needs of it. Every error about its content is a
// Fault.
func Read(kind, origin string, manifest jsontext.Value) (Manifest, error) {
	whole, err := json.Marshal(map[string]any{"kind": kind, "origin": origin, "manifest": manifest})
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
	var found content
	if err := json.Unmarshal(manifest, &found); err != nil {
		return Manifest{}, &Fault{Detail: "the manifest cannot be read"}
	}
	for _, use := range found.AboutPeople {
		if !slices.Contains(allowed, use) {
			return Manifest{}, &Fault{AboutPeople: true, Detail: "about_people: nothing on the platform may do " + use}
		}
	}
	if kind == "agent" && origin == "external" {
		return found.client(), nil
	}
	return found.of(kind)
}

// client returns what an AI client declares. It plans and acts outside the platform, always for the
// person in front of it, and only reads.
func (c content) client() Manifest {
	return Manifest{DataClasses: c.DataClasses, Limits: limits.Limits{
		Tools: c.Tools, DataClasses: c.DataClasses, Autonomy: limits.Assist,
	}}
}

// of returns what a manifest of a kind declares, and refuses what the schema cannot see.
func (c content) of(kind string) (Manifest, error) {
	switch kind {
	case "agent":
		return c.agent()
	case "tool":
		return Manifest{Limits: limits.Limits{ActionTypes: c.ActionTypes, Autonomy: c.ceiling()}}, nil
	case "skill":
		parts := skill.FindStringSubmatch(c.Body)
		if parts == nil {
			return Manifest{}, &Fault{Detail: "body: SKILL.md begins with name and description between two lines ---"}
		}
		return Manifest{Name: parts[1]}, nil
	case "knowledge_space":
		return Manifest{DataClasses: []string{c.DataClass}}, nil
	case "model":
		return Manifest{DataClasses: c.DataClasses, Limits: limits.Limits{DataClasses: c.DataClasses}}, nil
	case "app":
		return c.app()
	}
	return Manifest{Name: c.Name, Version: c.Version, Purpose: c.Purpose}, nil
}

// agent returns what an agent of the platform declares. What it does not name it may not have.
func (c content) agent() (Manifest, error) {
	if c.MaxRuntime != "" {
		if _, err := c.MaxRuntime.Length(); err != nil {
			return Manifest{}, &Fault{Detail: "max_runtime: " + err.Error()}
		}
	}
	return Manifest{
		DataClasses: c.DataClasses, Organisational: c.Organisational, PeopleRelated: c.PeopleRelated,
		Limits: limits.Limits{
			ActionTypes: orNone(c.ActionTypes), Tools: orNone(c.Tools), Models: c.Models,
			DataClasses: c.DataClasses, Autonomy: c.Autonomy, RuleOfTwo: c.RuleOfTwo,
			MaxRuntime: c.MaxRuntime, MaxSteps: c.MaxSteps, MaxSessions: c.MaxSessions,
		},
	}, nil
}

// orNone returns an empty list for one that is not there.
func orNone(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// ceiling returns the highest autonomy with which an agent may use a tool: what its class allows, more
// with a guardian in front of it, and never unattended when somebody has to find out about a lost
// answer (K11 LLD 2.1 and 2.4).
func (c content) ceiling() limits.Autonomy {
	switch {
	case c.ToolClass == "C" && !c.Guardian:
		return limits.Assist
	case c.ToolClass == "B" && !c.Guardian, c.Outcome.Guarantee == "unverifiable":
		return limits.Supervised
	}
	return limits.Unattended
}
