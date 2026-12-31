// Package policy decides single questions with the Cedar policies of K03 (K03 LLD 4 and 5). It reads
// the entity model and the policy sets, puts the rules of an area together and evaluates them with
// cedar-go. It knows neither the callers nor the steps that come before the policies.
package policy

import (
	"fmt"
	"slices"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/x/exp/schema"
	"github.com/cedar-policy/cedar-go/x/exp/schema/resolved"
	"github.com/cedar-policy/cedar-go/x/exp/schema/validate"
)

// namespace holds every entity type and every action of the platform.
const namespace = "Mycelvion::"

// Schema is the entity model of the policies (contract k03.policy-schema.v1).
type Schema struct {
	model     *resolved.Schema
	validator *validate.Validator
}

// ReadSchema reads an entity model in Cedar's own format.
func ReadSchema(text []byte) (*Schema, error) {
	var parsed schema.Schema
	if err := parsed.UnmarshalCedar(text); err != nil {
		return nil, fmt.Errorf("read policy schema: %w", err)
	}
	model, err := parsed.Resolve()
	if err != nil {
		return nil, fmt.Errorf("resolve policy schema: %w", err)
	}
	return &Schema{model: model, validator: validate.New(model)}, nil
}

// Entity names an entity by its type, e.g. Person, and its ID.
func Entity(kind, id string) cedar.EntityUID {
	return cedar.NewEntityUID(cedar.EntityType(namespace+kind), cedar.String(id))
}

// Action names an action, e.g. read.
func Action(name string) cedar.EntityUID {
	return Entity("Action", name)
}

// HasAction reports whether an action exists that can be asked about. The groups execute and approve
// are none.
func (s *Schema) HasAction(name string) bool {
	found, known := s.model.Actions[Action(name)]
	return known && found.AppliesTo != nil
}

// Applies reports whether an action exists for a kind of principal and a kind of resource.
func (s *Schema) Applies(name, principal, resource string) bool {
	found, known := s.model.Actions[Action(name)]
	return known && found.AppliesTo != nil &&
		slices.Contains(found.AppliesTo.Principals, cedar.EntityType(namespace+principal)) &&
		slices.Contains(found.AppliesTo.Resources, cedar.EntityType(namespace+resource))
}

// modes are the ways to use a resource (ADR-0022). The typed actions are members of one of them.
var modes = []string{"read", "write", "change", "delete", "disclose"}

// Mode returns how an action uses its resource: the mode a scope needs to cover it. It is empty for an
// action that nobody can delegate.
func (s *Schema) Mode(name string) string {
	switch name {
	case "personal.read", "model.use":
		return "read"
	case "personal.write":
		return "write"
	case "agent.request":
		// Whoever asks another agent tells it something.
		return "disclose"
	}
	for _, mode := range modes {
		if name == mode || s.isMember(name, mode) {
			return mode
		}
	}
	return ""
}

// IsTyped reports whether an action is an action type of K11 (crossing 3).
func (s *Schema) IsTyped(name string) bool {
	return s.isMember(name, "execute")
}

// isMember reports whether an action belongs to a group of actions.
func (s *Schema) isMember(name, group string) bool {
	found, known := s.model.Actions[Action(name)]
	return known && found.Entity.Parents.Contains(Action(group))
}

// view is what the rules see during one question: its entities, and the actions with their groups,
// so that a rule about a group such as execute finds its members.
type view struct {
	schema   *Schema
	entities cedar.EntityGetter
	// missing are the people a rule looked for in vain.
	missing []string
}

// Get implements cedar.EntityGetter.
func (v *view) Get(uid cedar.EntityUID) (cedar.Entity, bool) {
	if found, known := v.schema.model.Actions[uid]; known {
		return found.Entity, true
	}
	found, known := v.entities.Get(uid)
	if !known && uid.Type == personType {
		v.missing = append(v.missing, string(uid.ID))
	}
	return found, known
}
