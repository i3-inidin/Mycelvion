// Tests of resources as callers describe them.

package policy

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/x/exp/schema/resolved"
)

const (
	anna = "p-01h2xcejqtf2nbrexx3vqjhp41"
	desk = "a-01h2xcejqtf2nbrexx3vqjhp42"
)

// document returns the attributes of a document that a person and two groups may read.
func document() map[string]any {
	return map[string]any{
		"area": "sales", "data_class": "internal", "source": "files",
		"readers": []any{"g-1", "g-2"}, "reader_persons": []any{anna},
	}
}

func TestResource(t *testing.T) {
	schema := shipped(t).Schema
	entity, err := schema.Resource("Document", "doc-1", document())
	if err != nil {
		t.Fatal(err)
	}
	expected := cedar.NewRecord(cedar.RecordMap{
		"area": Entity("Area", "sales"), "data_class": cedar.String("internal"), "source": cedar.String("files"),
		"readers":        cedar.NewSet(Entity("Group", "g-1"), Entity("Group", "g-2")),
		"reader_persons": cedar.NewSet(Entity("Person", anna)),
	})
	if entity.UID != Entity("Document", "doc-1") || !entity.Attributes.Equal(expected) {
		t.Errorf("entity %v", entity)
	}
	if err := schema.validator.Entity(entity); err != nil {
		t.Errorf("does not fit the model: %v", err)
	}
}

func TestResourceThatCannotBeUnderstood(t *testing.T) {
	schema := shipped(t).Schema
	for _, test := range []struct {
		name      string
		change    func(attributes map[string]any)
		attribute string
	}{
		{"unknown attribute", func(a map[string]any) { a["embargo"] = "2027" }, "embargo"},
		{"attribute of another resource", func(a map[string]any) { a["kind"] = "calendar" }, "kind"},
		{"no area", func(a map[string]any) { delete(a, "area") }, "area"},
		{"area that is none", func(a map[string]any) { a["area"] = "Sales!" }, "area"},
		{"number for a text", func(a map[string]any) { a["data_class"] = 3.0 }, "data_class"},
		{"nothing for a text", func(a map[string]any) { a["data_class"] = nil }, "data_class"},
		{"text for a list", func(a map[string]any) { a["readers"] = "g-1" }, "readers"},
		{"number in a list", func(a map[string]any) { a["readers"] = []any{"g-1", 2.0} }, "readers"},
		{"empty group", func(a map[string]any) { a["readers"] = []any{""} }, "readers"},
		{"name instead of a pseudonym", func(a map[string]any) { a["owner"] = "anna" }, "owner"},
		{"agent as a person", func(a map[string]any) { a["reader_persons"] = []any{desk} }, "reader_persons"},
	} {
		t.Run(test.name, func(t *testing.T) {
			attributes := document()
			test.change(attributes)
			_, err := schema.Resource("Document", "doc-1", attributes)
			var fault *AttributeError
			if !errors.As(err, &fault) || fault.Attribute != test.attribute {
				t.Errorf("error %v, expected one about %s", err, test.attribute)
			}
		})
	}
	if _, err := schema.Resource("Dokument", "doc-1", nil); err == nil {
		t.Error("took a resource the model does not have")
	}
}

// K03 LLD 4.1 lists the resources a question can be about. Each of them can be described with the
// types of values that a question can carry.
func TestEveryResourceOfTheModelCanBeDescribed(t *testing.T) {
	schema := shipped(t).Schema
	examples := map[cedar.EntityType]any{personType: anna, areaType: "sales"}
	for uid, action := range schema.model.Actions {
		if action.AppliesTo == nil {
			continue
		}
		for _, kind := range action.AppliesTo.Resources {
			attributes := map[string]any{}
			for name, attribute := range schema.model.Entities[kind].Shape {
				attributes[string(name)] = sample(attribute.Type, examples)
			}
			name := strings.TrimPrefix(string(kind), namespace)
			if _, err := schema.Resource(name, "x", attributes); err != nil {
				t.Errorf("%s of %s: %v", name, uid, err)
			}
		}
	}
}

// sample returns a JSON value of a type.
func sample(kind resolved.IsType, entities map[cedar.EntityType]any) any {
	switch expected := kind.(type) {
	case resolved.StringType:
		return "text"
	case resolved.BoolType:
		return true
	case resolved.SetType:
		return []any{sample(expected.Element, entities)}
	case resolved.EntityType:
		if value, known := entities[cedar.EntityType(expected)]; known {
			return value
		}
		return "id"
	}
	return nil
}

// Whatever a caller says about a resource: either K03 refuses it, or it fits the entity model.
func FuzzResourceFitsTheModel(f *testing.F) {
	for kind, attributes := range map[string]string{
		"Document": `{"area":"sales","data_class":"internal","source":"s","readers":["g"],` +
			`"reader_persons":["` + anna + `"]}`,
		"Target": `{"area":"sales","data_class":"internal","kind":"mailbox","owner":"` + anna + `"}`,
		"Agent": `{"area":"sales","state":"active","autonomy_ceiling":"assist","risk_class":"low",` +
			`"listed":true}`,
		"Model":         `{"data_classes":["internal",{}],"location":null}`,
		"PersonalStore": `{"owner":{"__entity":{"type":"Mycelvion::Person","id":"x"}}}`,
		"Nothing":       `{"area":"sales"}`,
	} {
		f.Add(kind, "id-1", attributes)
	}
	product, err := ReadShipped()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, kind, id, text string) {
		var attributes map[string]any
		if json.Unmarshal([]byte(text), &attributes) != nil {
			t.Skip("no JSON object")
		}
		entity, err := product.Schema.Resource(kind, id, attributes)
		if err != nil {
			return
		}
		if err := product.Schema.validator.Entity(entity); err != nil {
			t.Errorf("%s with %s: %v", kind, text, err)
		}
	})
}
