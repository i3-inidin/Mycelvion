// Forms of JSON texts that are no message between components.

package contract

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Form is a JSON schema that belongs to a program and not to a contract, e.g. the form in which a model
// has to answer. The same text tells the other side what is wanted and checks what comes back.
type Form struct {
	text   jsontext.Value
	schema *jsonschema.Schema
}

// MustForm reads the schema of a form; a broken one is a build error.
func MustForm(text string) *Form {
	form, err := readForm(text, "")
	if err != nil {
		panic(err)
	}
	return form
}

// outward are the keywords with which a schema names itself or another document.
var outward = []string{"$schema", "$id", "$anchor", "$dynamicRef", "$dynamicAnchor", "$recursiveRef", "$vocabulary"}

// ReadForm reads the schema of a form that arrives while the program runs, e.g. from the definition of a workflow or
// as the parameters of a tool. The error says what is wrong with it. Everything the schema means has to be in the text
// itself: a reference to another document is refused, because reading that one would open a file or an address which
// the author of the schema has chosen.
func ReadForm(text string) (*Form, error) {
	document, err := jsonschema.UnmarshalJSON(strings.NewReader(text))
	if err != nil {
		return nil, fmt.Errorf("read form: %w", err)
	}
	if err := inside(document); err != nil {
		return nil, err
	}
	return readForm(text, "")
}

// inside returns an error if a schema leads out of its own text. A member of this name whose value is no text is
// the description of a field with that name.
func inside(part any) error {
	switch found := part.(type) {
	case []any:
		for _, each := range found {
			if err := inside(each); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, name := range outward {
			if _, names := found[name].(string); names {
				return fmt.Errorf("a schema of its own has no %s", name)
			}
		}
		if to, refers := found["$ref"].(string); refers && !strings.HasPrefix(to, "#/") {
			return errors.New("$ref may only lead to a part of the same schema, as in #/$defs/address")
		}
		for _, each := range found {
			if err := inside(each); err != nil {
				return err
			}
		}
	}
	return nil
}

// readForm reads a schema and compiles the part a JSON pointer leads to.
func readForm(text, part string) (*Form, error) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader([]byte(text)))
	if err != nil {
		return nil, fmt.Errorf("read form: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err := compiler.AddResource(resource, document); err != nil {
		return nil, fmt.Errorf("read form: %w", err)
	}
	schema, err := compiler.Compile(resource + "#" + part)
	if err != nil {
		return nil, fmt.Errorf("compile form: %w", err)
	}
	return &Form{jsontext.Value(text), schema}, nil
}

// MustPart returns the form of a part, e.g. of one member of a list, by a JSON pointer into the schema.
func (f *Form) MustPart(pointer string) *Form {
	part, err := readForm(string(f.text), pointer)
	if err != nil {
		panic(err)
	}
	return part
}

// Schema returns the JSON schema of the whole form.
func (f *Form) Schema() jsontext.Value {
	return f.text.Clone()
}

// Check checks a JSON text. The error is a Fault for the place, which names fields and never values.
func (f *Form) Check(place string, text []byte) error {
	value, err := decode(text)
	if err != nil {
		return &Fault{place, []string{"is not valid JSON"}}
	}
	return validate(place, f.schema, value)
}
