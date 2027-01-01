// Forms of JSON texts that are no message between components.

package contract

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"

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

// ReadForm reads the schema of a form that comes from elsewhere, e.g. from the definition of a workflow. The
// error says what is wrong with it.
func ReadForm(text string) (*Form, error) {
	return readForm(text, "")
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
