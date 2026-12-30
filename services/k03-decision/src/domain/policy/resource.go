// The resource of a question: from what the caller says about it to an entity of the model
// (K03 LLD 4.1).

package policy

import (
	"errors"
	"maps"
	"slices"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/x/exp/schema/resolved"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The types an attribute can point to whose IDs have a form of their own.
const (
	personType cedar.EntityType = namespace + "Person"
	areaType   cedar.EntityType = namespace + "Area"
)

// AttributeError says what K03 does not understand about a resource.
type AttributeError struct {
	Attribute string
	Reason    string
}

// Error implements error.
func (e *AttributeError) Error() string {
	return "attribute " + e.Attribute + " " + e.Reason
}

// Resource builds the entity a question is about. Attributes are named as in the model; people are
// given by their pseudonym, groups and areas by their ID. An attribute the model does not have for
// this kind of resource, one that is missing and a value of another type are errors: each could be
// the one that restricts, so none may be overlooked.
func (s *Schema) Resource(kind, id string, attributes map[string]any) (cedar.Entity, error) {
	uid := Entity(kind, id)
	model, known := s.model.Entities[uid.Type]
	if !known {
		return cedar.Entity{}, &AttributeError{"type", "is not in the entity model"}
	}
	values := make(cedar.RecordMap, len(attributes))
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		attribute, known := model.Shape[cedar.String(name)]
		if !known {
			return cedar.Entity{}, &AttributeError{name, "is not part of " + kind}
		}
		value, err := convert(attributes[name], attribute.Type)
		if err != nil {
			return cedar.Entity{}, &AttributeError{name, err.Error()}
		}
		values[cedar.String(name)] = value
	}
	for _, name := range slices.Sorted(maps.Keys(model.Shape)) {
		if _, given := values[name]; !given && !model.Shape[name].Optional {
			return cedar.Entity{}, &AttributeError{string(name), "is missing"}
		}
	}
	return cedar.Entity{UID: uid, Attributes: cedar.NewRecord(values)}, nil
}

// convert turns a decoded JSON value into the Cedar value of a type.
func convert(value any, kind resolved.IsType) (cedar.Value, error) {
	switch expected := kind.(type) {
	case resolved.StringType:
		if text, fits := value.(string); fits {
			return cedar.String(text), nil
		}
	case resolved.BoolType:
		if flag, fits := value.(bool); fits {
			return cedar.Boolean(flag), nil
		}
	case resolved.EntityType:
		if text, fits := value.(string); fits {
			return reference(cedar.EntityType(expected), text)
		}
	case resolved.SetType:
		if list, fits := value.([]any); fits {
			return convertAll(list, expected.Element)
		}
	default:
		return nil, errors.New("has a type that K03 cannot take from a question")
	}
	return nil, errors.New("has a value of another type")
}

// convertAll turns a list into a set.
func convertAll(list []any, kind resolved.IsType) (cedar.Value, error) {
	members := make([]cedar.Value, len(list))
	for index, each := range list {
		member, err := convert(each, kind)
		if err != nil {
			return nil, err
		}
		members[index] = member
	}
	return cedar.NewSet(members...), nil
}

// reference names the entity an attribute points to.
func reference(kind cedar.EntityType, id string) (cedar.Value, error) {
	switch kind {
	case personType:
		if person, err := wire.ParsePseudonym(id); err != nil || !person.IsPerson() {
			return nil, errors.New("is not the pseudonym of a person")
		}
	case areaType:
		if _, err := wire.ParseArea(id); err != nil {
			return nil, errors.New("is not an area")
		}
	default:
		if id == "" {
			return nil, errors.New("is empty")
		}
	}
	return cedar.NewEntityUID(kind, cedar.String(id)), nil
}
