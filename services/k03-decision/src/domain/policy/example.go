// Examples: questions with the answer the rules must give, in the format of
// contracts/k03-policies/tests. Every policy set brings some (K03 LLD 5.2).

package policy

import (
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/cedar-policy/cedar-go"
)

// Example is a question with the answer it must get.
type Example struct {
	Name    string
	Allowed bool
	Request cedar.Request
}

// NewExample builds an example and checks its question against the entity model. The question is
// principal, action and resource; principal and resource are written as in Cedar but without the
// namespace, e.g. Person::"p-anna". The context is JSON in Cedar's format.
func (s *Schema) NewExample(name string, allowed bool, question [3]string, context []byte) (Example, error) {
	example := Example{Name: name, Allowed: allowed}
	request := &example.Request
	if err := request.Principal.UnmarshalCedar([]byte(namespace + question[0])); err != nil {
		return Example{}, fmt.Errorf("example %q: principal %.80q: %w", name, question[0], err)
	}
	request.Action = Action(question[1])
	if err := request.Resource.UnmarshalCedar([]byte(namespace + question[2])); err != nil {
		return Example{}, fmt.Errorf("example %q: resource %.80q: %w", name, question[2], err)
	}
	if err := json.Unmarshal(context, &request.Context); err != nil {
		return Example{}, fmt.Errorf("example %q: context: %w", name, err)
	}
	if err := s.validator.Request(*request); err != nil {
		return Example{}, fmt.Errorf("example %q: %w", name, err)
	}
	return example, nil
}

// ReadExamples reads the format of cases.tsv: expected result, name, principal, action, resource and
// context, separated by tabs. Lines that begin with # are comments.
func (s *Schema) ReadExamples(text []byte) ([]Example, error) {
	var examples []Example
	for line := range strings.Lines(string(text)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 6 || fields[0] != "ALLOW" && fields[0] != "DENY" {
			return nil, fmt.Errorf("example %.80q is not in the format of cases.tsv", line)
		}
		example, err := s.NewExample(fields[1], fields[0] == "ALLOW", [3]string(fields[2:5]), []byte(fields[5]))
		if err != nil {
			return nil, err
		}
		examples = append(examples, example)
	}
	return examples, nil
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

// Check asks the rules an example and returns an error when they answer differently.
func (c *Combination) Check(example Example, entities cedar.EntityGetter) error {
	result := c.Evaluate(example.Request, entities)
	if result.Allowed == example.Allowed && len(result.Faults) == 0 {
		return nil
	}
	return fmt.Errorf("example %q: allowed is %t and must be %t; rules %v, faults %v",
		example.Name, result.Allowed, example.Allowed, result.Rules, result.Faults)
}
