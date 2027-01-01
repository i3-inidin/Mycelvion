// Package definition reads what an agent says about itself: a manifest of kind agent (K08 LLD 2; contract
// k04.manifest.v1).
package definition

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed generated/k04.manifest.v1.json
var text []byte

// document is the contract k04.manifest.v1.
var document = contract.MustLoad(text)

// ErrManifest is wrapped when a manifest is not one of an agent. The text says what is wrong.
var ErrManifest = errors.New("the definition of the agent is not as k04.manifest.v1 says")

// Agent is what K06 needs of a manifest.
type Agent struct {
	// Models are those with which the agent is tested, and DataClasses those that it may touch.
	Models      []string `json:"models"`
	DataClasses []string `json:"data_classes"`
	// Tools and ActionTypes are what it can read and act with. The tools have no version.
	Tools       []string `json:"tools"`
	ActionTypes []string `json:"action_types"`
	// RuleOfTwo are the marks that a session of it may have (I-07).
	RuleOfTwo []string `json:"rule_of_two"`
	// Tools and ActionTypes are all that it may use. Skills and SkillSlots name what it loads.
	Tools       []string `json:"tools"`
	ActionTypes []string `json:"action_types"`
	Skills      []string `json:"skills"`
	SkillSlots  []string `json:"skill_slots"`
	// Instructions are what it is told.
	Instructions string `json:"instructions"`
	// MaxRuntime and MaxSteps are limits of one session; 0 when the manifest does not say them.
	MaxRuntime wire.Duration `json:"max_runtime"`
	MaxSteps   int           `json:"max_steps"`
}

// Read returns the agent of a manifest. Any other manifest is an error that wraps ErrManifest.
func Read(manifest jsontext.Value) (Agent, error) {
	whole, err := json.Marshal(map[string]any{"kind": "agent", "origin": "human", "manifest": manifest})
	if err != nil {
		return Agent{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	if err = document.CheckDocument(whole); err != nil {
		var fault *contract.Fault
		if errors.As(err, &fault) {
			return Agent{}, fmt.Errorf("%w: %s", ErrManifest, strings.Join(fault.Fields, "; "))
		}
		return Agent{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	var found Agent
	if err = json.Unmarshal(manifest, &found); err != nil {
		// The pattern of the contract lets some durations through that no program can use.
		return Agent{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	return found, nil
}
