// Examples: questions with the answer the rules must give. Every policy set brings some, and the
// contract has those of the shipped sets (K03 LLD 5.2, contracts/k03-policies/tests).

package policy

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/cedar-policy/cedar-go"
)

// Allow and Deny are the answers an example can expect.
const (
	Allow = "allow"
	Deny  = "deny"
)

// Example is a question with the answer it must get (PolicyTest of k03.decision.v1). Principal and
// resource are written as in Cedar but without the namespace, e.g. Person::"p-anna"; the context is
// JSON in Cedar's format.
type Example struct {
	Name      string         `json:"name"`
	Expected  string         `json:"expected"`
	Principal string         `json:"principal"`
	Action    string         `json:"action"`
	Resource  string         `json:"resource"`
	Context   jsontext.Value `json:"context"`
	// Features are the operator features that are on; all others are off.
	Features []string `json:"features,omitzero"`
}

// readExamples reads the format of cases.tsv: expected answer, name, principal, action, resource, context
// and, where the example needs some, operator features, separated by tabs. Lines that begin with # are
// comments.
func readExamples(text []byte) ([]Example, error) {
	var examples []Example
	for line := range strings.Lines(string(text)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 6 && len(fields) != 7 || fields[0] != "ALLOW" && fields[0] != "DENY" {
			return nil, fmt.Errorf("example %.80q is not in the format of cases.tsv", line)
		}
		example := Example{
			Name: fields[1], Expected: strings.ToLower(fields[0]), Principal: fields[2], Action: fields[3],
			Resource: fields[4], Context: jsontext.Value(fields[5]),
		}
		if len(fields) == 7 {
			example.Features = strings.Fields(fields[6])
		}
		examples = append(examples, example)
	}
	return examples, nil
}

// Question returns the question of an example. It must fit the entity model.
func (s *Schema) Question(example Example) (cedar.Request, error) {
	question := cedar.Request{Action: Action(example.Action)}
	if err := question.Principal.UnmarshalCedar([]byte(namespace + example.Principal)); err != nil {
		return cedar.Request{}, fmt.Errorf("example %q: principal %.80q: %w", example.Name, example.Principal, err)
	}
	if err := question.Resource.UnmarshalCedar([]byte(namespace + example.Resource)); err != nil {
		return cedar.Request{}, fmt.Errorf("example %q: resource %.80q: %w", example.Name, example.Resource, err)
	}
	if err := json.Unmarshal(example.Context, &question.Context); err != nil {
		return cedar.Request{}, fmt.Errorf("example %q: context: %w", example.Name, err)
	}
	if err := s.validator.Request(question); err != nil {
		return cedar.Request{}, fmt.Errorf("example %q: %w", example.Name, err)
	}
	return question, nil
}

// ReadEntities reads the entities of examples in Cedar's JSON format and checks them against the model.
func (s *Schema) ReadEntities(text []byte) (cedar.EntityMap, error) {
	var entities cedar.EntityMap
	if err := json.Unmarshal(text, &entities); err != nil {
		return nil, fmt.Errorf("entities of examples: %w", err)
	}
	for uid, entity := range entities {
		if err := s.validator.Entity(entity); err != nil {
			return nil, fmt.Errorf("entity %s of examples: %w", uid, err)
		}
	}
	return entities, nil
}

// Check asks the rules an example and returns an error when they answer differently, or when one of
// them cannot be evaluated.
func (c *Combination) Check(example Example, entities cedar.EntityGetter) error {
	question, err := c.schema.Question(example)
	if err != nil {
		return err
	}
	result := c.Evaluate(question, entities)
	switch {
	case len(result.Faults) > 0:
		return fmt.Errorf("example %q: rule %s cannot be evaluated: %s",
			example.Name, result.Faults[0].Rule, result.Faults[0].Reason)
	case result.Allowed && example.Expected != Allow:
		return fmt.Errorf("example %q: allowed by %s", example.Name, strings.Join(result.Rules, ", "))
	case !result.Allowed && example.Expected != Deny && len(result.Rules) == 0:
		return fmt.Errorf("example %q: denied, because no rule permits it", example.Name)
	case !result.Allowed && example.Expected != Deny:
		return fmt.Errorf("example %q: denied by %s", example.Name, strings.Join(result.Rules, ", "))
	}
	return nil
}
