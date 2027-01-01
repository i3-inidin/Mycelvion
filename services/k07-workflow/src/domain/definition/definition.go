// Package definition reads definitions of workflows and checks whatever can be checked before a run
// (K07 LLD 2 and 2.1; contract k07.definition.v1).
package definition

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed generated/k07.definition.v1.json
var contractText []byte

// document is the contract k07.definition.v1.
var document = contract.MustLoad(contractText)

// Definition is a workflow as its author has described it. It never changes.
type Definition struct {
	Name        string              `json:"name"`
	Version     string              `json:"version"`
	Description string              `json:"description"`
	Purpose     string              `json:"purpose"`
	Trigger     *Trigger            `json:"trigger"`
	Inputs      map[string]Field    `json:"inputs"`
	Schemas     map[string]Object   `json:"schemas"`
	Forms       map[string]Object   `json:"forms"`
	Templates   map[string]Template `json:"templates"`
	Steps       []*Step             `json:"steps"`

	// InputsClass is the data class of what a run is started with. It can be empty (K07 LLD 8.1).
	InputsClass string `json:"inputs_data_class"`

	// Manifest is the definition as K04 keeps it, canonical JSON (RFC 8785); Hash is that of its text.
	Manifest jsontext.Value `json:"-"`
	Hash     wire.Hash      `json:"-"`

	// position has the place of each step in the list.
	position map[string]int
}

// Trigger is the event that starts runs without a person (K07 LLD 3.2).
type Trigger struct {
	Event string `json:"event"`
	Front string `json:"front"`
}

// Template is the text of a message for each language.
type Template map[string]Message

// Message is what a person gets to read. {name} is the place for a value of the step that sends it.
type Message struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// Read reads the manifest of a version. The error is a list of Problems.
func Read(manifest jsontext.Value) (*Definition, error) {
	canonical, err := wire.CanonicalJSON(manifest)
	if err != nil {
		return nil, Problems{{"text", "is not valid JSON"}}
	}
	if err := fits(canonical); err != nil {
		return nil, err
	}
	read := &Definition{Manifest: canonical, Hash: wire.SHA256(canonical), position: map[string]int{}}
	if err := json.Unmarshal(canonical, read); err != nil {
		return nil, fmt.Errorf("read a definition that its contract allows: %w", err)
	}
	read.complete()
	if problems := read.check(); len(problems) > 0 {
		return nil, problems
	}
	return read, nil
}

// fits compares a manifest with the contract, which names the first fields that are wrong.
func fits(manifest jsontext.Value) error {
	return named(document.CheckDocument(manifest), "")
}

// named turns what a schema finds below a place into problems. Every other error stays as it is.
func named(err error, at string) error {
	var fault *contract.Fault
	if !errors.As(err, &fault) {
		return err
	}
	var problems Problems
	for _, field := range fault.Fields {
		place, what, _ := strings.Cut(field, " ")
		if what == "" {
			what = "the contract does not allow this value"
		}
		if at != "" {
			place = at + strings.TrimSuffix(place, "/")
		}
		problems.add(place, what)
	}
	return problems
}

// complete fills in what a definition may leave out.
func (d *Definition) complete() {
	for index, step := range d.Steps {
		step.place = fmt.Sprintf("/steps/%d", index)
		if _, twice := d.position[step.ID]; !twice {
			d.position[step.ID] = index
		}
		if step.Kind == TaskStep && len(step.Outcomes) == 0 {
			step.Outcomes = []string{"done"}
		}
		if step.Next != "" {
			continue
		}
		step.Next = End
		if index+1 < len(d.Steps) {
			step.Next = d.Steps[index+1].ID
		}
	}
}

// Step returns the step with an ID.
func (d *Definition) Step(id string) (*Step, bool) {
	index, found := d.position[id]
	if !found {
		return nil, false
	}
	return d.Steps[index], true
}

// Span is how long something takes at most or lasts, between a second and the longest run.
type Span time.Duration

const (
	// longest is how long a run takes at most (K07 LLD 2).
	longest = Span(90 * 24 * time.Hour)
	// noSpan stands for a duration that is none for a workflow; the checks report it.
	noSpan = Span(-1)
)

// UnmarshalText implements encoding.TextUnmarshaler.
func (s *Span) UnmarshalText(text []byte) error {
	length, err := wire.ParseDuration(string(text))
	*s = Span(length)
	if err != nil || *s <= 0 || *s > longest {
		*s = noSpan
	}
	return nil
}
