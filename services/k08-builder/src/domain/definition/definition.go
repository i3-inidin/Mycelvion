// Package definition reads what an agent says about itself: a manifest of kind agent (K08 LLD 2; contract
// k04.manifest.v1).
package definition

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

//go:embed generated/k04.manifest.v1.json
var text []byte

// document is the contract k04.manifest.v1.
var document = contract.MustLoad(text)

// allowed is what an agent may do with data about other people. Whatever else the contract names is there
// to be refused, by K04 and here: no setting allows it (ADR-0026, hard limits H-01 and H-05).
var allowed = []string{"availability", "absence", "working_time", "stated_wishes"}

// Definition is what the builder itself needs of a manifest. The rest is for those who run the agent.
type Definition struct {
	Models          []string `json:"models"`
	Tools           []string `json:"tools"`
	ActionTypes     []string `json:"action_types"`
	KnowledgeSpaces []string `json:"knowledge_spaces"`
	// Triggers are the ways to start it besides a person's own start: schedule and event.
	Triggers []string `json:"triggers"`
	// RuleOfTwo are the properties that a session of it may combine, at most two (I-07).
	RuleOfTwo     []string      `json:"rule_of_two"`
	Autonomy      string        `json:"autonomy"`
	MaxRuntime    wire.Duration `json:"max_runtime"`
	PeopleRelated bool          `json:"people_related"`
	AboutPeople   []string      `json:"about_people"`
}

// Read returns the definition in a manifest. One that K04 would not take is a refusal.
func Read(manifest jsontext.Value) (Definition, error) {
	found, problems := read(manifest)
	if len(problems) > 0 {
		return Definition{}, refusal.New(refusal.InvalidManifest, strings.Join(problems, "; "))
	}
	return found, nil
}

// Known returns what a manifest says already that somebody is still working on. A member that is missing or
// not as the contract says is empty; Problems names it.
func Known(manifest jsontext.Value) Definition {
	var known Definition
	var members map[string]jsontext.Value
	if err := json.Unmarshal(manifest, &members); err != nil {
		return known
	}
	for name, value := range members {
		alone, err := json.Marshal(map[string]jsontext.Value{name: value})
		if err != nil || !fits(alone, name) {
			continue
		}
		if read := known; json.Unmarshal(alone, &read) == nil {
			known = read
		}
	}
	return known
}

// fits reports whether the contract allows the value of a member that is alone in a manifest.
func fits(manifest jsontext.Value, member string) bool {
	var fault *contract.Fault
	if err := check(manifest); !errors.As(err, &fault) {
		return err == nil
	}
	place := "/manifest/" + member
	return !slices.ContainsFunc(fault.Fields, func(field string) bool {
		after, about := strings.CutPrefix(field, place)
		return about && (after == "" || strings.ContainsAny(after[:1], "/ "))
	})
}

// check compares a manifest with the contract. What it finds is a contract.Fault.
func check(manifest jsontext.Value) error {
	whole, err := json.Marshal(map[string]any{"kind": "agent", "origin": "human", "manifest": manifest})
	if err != nil {
		return err
	}
	return document.CheckDocument(whole)
}

// Problems returns what is missing or wrong in a manifest, and nothing for one that K04 takes.
func Problems(manifest jsontext.Value) []string {
	_, problems := read(manifest)
	return problems
}

// read reads a manifest and says what is wrong with it.
func read(manifest jsontext.Value) (Definition, []string) {
	var fault *contract.Fault
	if err := check(manifest); errors.As(err, &fault) {
		return Definition{}, inWords(fault.Fields)
	} else if err != nil {
		return Definition{}, []string{"it is not valid JSON"}
	}
	var found Definition
	if err := json.Unmarshal(manifest, &found); err != nil {
		// The pattern of the contract lets some durations through that no program can use.
		return Definition{}, []string{"max_runtime: not a duration, e.g. PT15M"}
	}
	problems := []string{}
	for _, use := range found.AboutPeople {
		if !slices.Contains(allowed, use) {
			problems = append(problems, fmt.Sprintf("about_people: nothing on the platform may do %s", use))
		}
	}
	return found, problems
}

// inWords says about the fields of a fault what is wrong with them.
func inWords(fields []string) []string {
	words := make([]string, len(fields))
	for index, field := range fields {
		field = strings.TrimLeft(strings.TrimPrefix(field, "/manifest"), "/ ")
		if !strings.Contains(field, " ") {
			field += ": not a value that the contract allows"
		}
		words[index] = field
	}
	return words
}
