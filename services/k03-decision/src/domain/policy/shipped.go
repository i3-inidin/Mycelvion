// What the product release brings: the entity model, the two sets every area starts with, and their
// examples. They are part of the program, so the signature of the release covers them (K03 LLD 5.1).

package policy

import (
	_ "embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cedar-policy/cedar-go"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	//go:embed generated/k03-policy.cedarschema
	schemaText []byte
	//go:embed generated/baseline.cedar
	baselineText []byte
	//go:embed generated/default.cedar
	defaultText []byte
	//go:embed generated/cases.tsv
	examplesText []byte
	//go:embed generated/entities.json
	entitiesText []byte
)

// versionLine finds the version in the header of a shipped set.
var versionLine = regexp.MustCompile(`(?m)^//.*\bVersion: ([1-9][0-9]*)\.`)

// Shipped holds the entity model and the sets of the product release.
type Shipped struct {
	Schema   *Schema
	Baseline *Set
	Default  *Set
	// Examples are those of both sets and of the example sets of the contract, Entities what they
	// need; Written is the same in Cedar's JSON format.
	Examples []Example
	Entities cedar.EntityMap
	Written  []jsontext.Value
}

// ReadShipped reads and checks what is built into the program.
func ReadShipped() (*Shipped, error) {
	schema, err := ReadSchema(schemaText)
	if err != nil {
		return nil, err
	}
	baseline, err := schema.readShipped(Baseline, baselineText)
	if err != nil {
		return nil, err
	}
	standard, err := schema.readShipped(Default, defaultText)
	if err != nil {
		return nil, err
	}
	examples, err := readExamples(examplesText)
	if err != nil {
		return nil, err
	}
	entities, err := schema.ReadEntities(entitiesText)
	if err != nil {
		return nil, err
	}
	var written []jsontext.Value
	if err := json.Unmarshal(entitiesText, &written); err != nil {
		return nil, err
	}
	return &Shipped{
		Schema: schema, Baseline: baseline, Default: standard, Examples: examples, Entities: entities, Written: written,
	}, nil
}

// Forbidden returns the examples that a rule of the baseline denies. They hold in every area, whatever
// its sets say and whatever features are on; the others can change, because an area may narrow the
// default tier.
func (s *Shipped) Forbidden() ([]Example, error) {
	sets, err := s.With()
	if err != nil {
		return nil, err
	}
	plain, err := sets.Apply(nil)
	if err != nil {
		return nil, err
	}
	var found []Example
	for _, example := range s.Examples {
		question, err := s.Schema.Question(example)
		if err != nil {
			return nil, err
		}
		result := plain.Evaluate(question, s.Entities)
		if slices.ContainsFunc(result.Rules, func(rule string) bool {
			return strings.HasPrefix(rule, string(Baseline)+".")
		}) {
			found = append(found, example)
		}
	}
	return found, nil
}

// readShipped reads the set of a tier. It has the name of its tier.
func (s *Schema) readShipped(tier Tier, text []byte) (*Set, error) {
	found := versionLine.FindSubmatch(text)
	if found == nil {
		return nil, fmt.Errorf("policy set %s has no version", tier)
	}
	version, err := strconv.Atoi(string(found[1]))
	if err != nil {
		return nil, fmt.Errorf("policy set %s: %w", tier, err)
	}
	rules, err := s.ReadRules(string(tier), tier, text)
	if err != nil {
		return nil, fmt.Errorf("policy set %s: %w", tier, err)
	}
	return &Set{
		Name: string(tier), Tier: tier, Version: version, Hash: wire.SHA256(text), Text: string(text), Rules: rules,
	}, nil
}
