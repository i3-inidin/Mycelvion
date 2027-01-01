// Values that a run gets from people: its inputs, and what somebody fills in for a task.

package definition

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// Started checks the inputs of a new run and returns them as expressions read them. All have to be given.
func (d *Definition) Started(inputs jsontext.Value) (map[string]any, error) {
	return Object{Type: "object", Required: names(d.Inputs), Properties: d.Inputs}.read("/inputs", inputs)
}

// Filled checks what a person has filled in for a task and returns it as expressions read it. For a task
// without a form that is nothing.
func (d *Definition) Filled(task *Step, values jsontext.Value) (map[string]any, error) {
	form := d.Forms[task.Form.Name()]
	form.Type = "object"
	return form.read("/values", values)
}

// read checks an object that somebody has sent. A refusal names places below at and never a value.
func (o Object) read(at string, given jsontext.Value) (map[string]any, error) {
	if len(given) == 0 {
		given = jsontext.Value("{}")
	}
	if !given.IsValid() {
		return nil, refused(Problems{{Place: at, What: "is not valid JSON"}})
	}
	if err := o.fits(at, given); err != nil {
		return nil, refused(err)
	}
	var members map[string]jsontext.Value
	if err := json.Unmarshal(given, &members); err != nil {
		return nil, fmt.Errorf("read values that fit their form: %w", err)
	}
	values := make(map[string]any, len(members))
	for _, name := range names(members) {
		value, err := o.Properties[name].read(at+"/"+name, members[name])
		if err != nil {
			return nil, refused(err)
		}
		values[name] = value
	}
	return values, nil
}

// fits compares an object with its description, which is a JSON schema except that it leaves out what a
// contract says about all of them: there are no other members.
func (o Object) fits(at string, given jsontext.Value) error {
	o.DataClass = "" // is no word of JSON Schema
	schema, err := json.Marshal(struct {
		Object

		Others bool `json:"additionalProperties"`
	}{Object: o})
	if err != nil {
		return fmt.Errorf("write a form as a schema: %w", err)
	}
	form, err := contract.ReadForm(string(schema))
	if err != nil {
		return fmt.Errorf("a form of a definition that has passed its checks: %w", err)
	}
	return named(form.Check("values", given), at)
}

// read returns a value that fits the field with the type that expressions expect.
func (f Field) read(at string, value jsontext.Value) (any, error) {
	var err error
	switch f.Type {
	case "string":
		var text string
		err = json.Unmarshal(value, &text)
		return text, err
	case "boolean":
		var truth bool
		err = json.Unmarshal(value, &truth)
		return truth, err
	}
	// The value fits its form, so it is a number. Only one that is too large for the program gives none.
	number, isNumber := size(value)
	isWhole := f.Type == "integer"
	if !isNumber || isWhole && math.Abs(number) > largest {
		return nil, Problems{{Place: at, What: "is too large to be kept as it is"}}
	}
	if isWhole {
		return int64(number), nil
	}
	return number, nil
}

// refused makes a refusal of problems with what somebody has sent. Every other error stays as it is.
func refused(err error) error {
	if problems, is := errors.AsType[Problems](err); is {
		return refusal.New(refusal.InvalidRequest, problems.Error())
	}
	return err
}
