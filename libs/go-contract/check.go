// Checks of JSON texts against the schemas of a contract, and faults that name fields, never values.

package contract

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"net/url"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// maxFields bounds how many fields a fault names.
const maxFields = 5

// Fault says which part of a message does not match the contract. It names fields and never their
// values, so it may be logged and sent to the caller.
type Fault struct {
	// Place is path, query, header, body, answer, event or document.
	Place string
	// Fields are the paths of the fields that do not match.
	Fields []string
}

// Error implements error.
func (f *Fault) Error() string {
	return f.Place + " does not match the contract: " + strings.Join(f.Fields, ", ")
}

// Event is one event type of an AsyncAPI contract.
type Event struct {
	Message string `json:"message"`
	Subject string `json:"subject"`
	Schema  string `json:"schema"`

	contract *Contract
}

// Check checks the JSON text of an event.
func (e *Event) Check(text []byte) error {
	return e.contract.checkJSON("event", e.Schema, text)
}

// AllowsConsumer reports whether a workload is a consumer of the event's contract.
func (e *Event) AllowsConsumer(workload string) bool {
	return includes(e.contract.consumers, workload)
}

// checkJSON checks a JSON text against a named schema. Double member names and invalid Unicode are
// refused first, because two readers could understand such a text differently.
func (c *Contract) checkJSON(place, name string, text []byte) error {
	if !jsontext.Value(text).IsValid() {
		return &Fault{place, []string{"is not valid JSON"}}
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		return &Fault{place, []string{"is not valid JSON"}}
	}
	return c.check(place, name, value)
}

// checkForm checks a form body as an object of texts.
func (c *Contract) checkForm(name, text string) error {
	fields, err := url.ParseQuery(text)
	if err != nil {
		return &Fault{"body", []string{"is not a form"}}
	}
	value := make(map[string]any, len(fields))
	for field, values := range fields {
		if len(values) != 1 {
			return &Fault{"body", []string{"has a field more than once"}}
		}
		value[field] = values[0]
	}
	return c.check("body", name, value)
}

// check validates a decoded value.
func (c *Contract) check(place, name string, value any) error {
	err := c.schemas[name].Validate(value)
	if err == nil {
		return nil
	}
	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return &Fault{place, []string{"cannot be checked"}}
	}
	return &Fault{place, collect(invalid, nil)}
}

// collect returns the paths of the innermost causes.
func collect(invalid *jsonschema.ValidationError, fields []string) []string {
	if len(invalid.Causes) > 0 {
		for _, cause := range invalid.Causes {
			fields = collect(cause, fields)
		}
		return fields
	}
	if len(fields) == maxFields {
		return fields
	}
	path := "/" + strings.Join(invalid.InstanceLocation, "/")
	switch reason := invalid.ErrorKind.(type) {
	case *kind.Required:
		path += " lacks " + strings.Join(reason.Missing, " and ")
	case *kind.AdditionalProperties:
		path += " has unknown fields"
	}
	return append(fields, path)
}
