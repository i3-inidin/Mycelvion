package sample_test

import (
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
)

// Every operation of real contracts gets a request and answers that pass the checks of the library.
func TestSamplesOfRealContracts(t *testing.T) {
	for _, file := range []string{"k13.evidence.v1.json", "k14.halt.v1.json"} {
		text, err := fs.ReadFile(os.DirFS("../testdata/generated"), file)
		if err != nil {
			t.Fatal(err)
		}
		for _, operation := range contract.MustLoad(text).Operations() {
			t.Run(operation.ID, func(t *testing.T) {
				checkRequest(t, operation)
				checkAnswers(t, operation)
			})
		}
	}
}

// checkRequest makes a request and checks it as a server does.
func checkRequest(t *testing.T, operation *contract.Operation) {
	t.Helper()
	request, err := sample.NewRequest(operation)
	if err != nil {
		t.Fatal(err)
	}
	if err := operation.CheckParameters(request.Path, request.Query, request.Header); err != nil {
		t.Error(err)
	}
	if _, err := operation.CheckRequest(request.MediaType, request.Body); err != nil {
		t.Errorf("%v: %s", err, request.Body)
	}
}

// checkAnswers makes every answer that is not an error and checks it as a client does.
func checkAnswers(t *testing.T, operation *contract.Operation) {
	t.Helper()
	for status := range operation.Responses {
		number, err := strconv.Atoi(status)
		if err != nil || number >= http.StatusBadRequest {
			continue
		}
		answer, err := sample.Answer(operation, number)
		if err != nil {
			t.Error(err)
			continue
		}
		if err := operation.CheckResponse(number, answer.MediaType, answer.Body); err != nil {
			t.Errorf("%v: %s", err, answer.Body)
		}
	}
}

// schemas shows each choice of the schema language that the contracts use.
const schemas = `{
 "Choice": {"oneOf": [
  {"type": "object", "required": ["kind", "person"],
   "properties": {"kind": {"const": "person"}, "person": {"type": "string", "pattern": "^p-[0-9a-z]{26}$"}}},
  {"type": "object", "required": ["kind"], "properties": {"kind": {"const": "agent"}}}]},
 "Both": {"allOf": [{"$ref": "#/$defs/Choice"}, {"required": ["reason"]}], "properties":
  {"reason": {"type": "string", "minLength": 40}}},
 "Condition": {"type": "object", "required": ["reaction"],
  "properties": {"reaction": {"enum": ["wait_once", "abort"]}, "wait": {"type": "integer", "minimum": 50}},
  "if": {"properties": {"reaction": {"const": "wait_once"}}}, "then": {"required": ["wait"]}},
 "Different": {"type": "array", "minItems": 3, "uniqueItems": true, "items": {"enum": ["a", "b", "c", "d"]}},
 "Names": {"type": "object", "minProperties": 2, "propertyNames": {"pattern": "^[a-z]+\\.[a-z]{2,4}$"},
  "additionalProperties": {"type": "integer", "exclusiveMinimum": 0}},
 "Member": {"type": "object", "minProperties": 1, "additionalProperties": false,
  "properties": {"one": {"type": "string"}, "other": {"type": "string"}}},
 "Between": {"type": "number", "exclusiveMinimum": 0, "exclusiveMaximum": 1},
 "Long": {"type": "string", "pattern": "^[a-z0-9][a-z0-9.-]*$", "minLength": 12},
 "Moment": {"type": "string", "format": "date-time", "pattern": "\\.[0-9]{3}Z$"},
 "Tree": {"type": "object", "required": ["children"],
  "properties": {"children": {"type": "array", "items": {"$ref": "#/$defs/Tree"}}}},
 "Nothing": {"type": ["null", "string"], "enum": [null]},
 "Impossible": {"type": "string", "minLength": 5, "maxLength": 4}
}`

// load returns a contract with one event for a schema.
func load(t *testing.T, schema string) *contract.Contract {
	t.Helper()
	loaded, err := contract.Load([]byte(`{"contract": "k09.sample.v1", "version": "1.0.0", "consumers": ["k05"],
		"events": [{"message": "sample", "subject": "mycelvion.k09.sample", "schema": "` + schema + `"}],
		"schemas": {"$defs": ` + schemas + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

// A sample is checked before it is returned, so a text without an error matches its schema.
func TestEveryChoiceOfASchema(t *testing.T) {
	for _, schema := range []string{
		"Choice", "Both", "Condition", "Different", "Names", "Member", "Between", "Long", "Moment", "Tree", "Nothing",
	} {
		t.Run(schema, func(t *testing.T) {
			text, err := sample.Event(load(t, schema), "sample")
			if err != nil {
				t.Fatal(err)
			}
			t.Log(string(text))
		})
	}
}

// A schema that nothing matches gives an error and no message.
func TestNoSampleIsAnError(t *testing.T) {
	if text, err := sample.Event(load(t, "Impossible"), "sample"); err == nil {
		t.Errorf("got %s for a schema that nothing matches", text)
	}
	if _, err := sample.Event(load(t, "Tree"), "other"); err == nil {
		t.Error("got a sample for an event the contract does not have")
	}
}
