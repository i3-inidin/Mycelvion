// Values of attributes in the forms in which IDMs send them.

package scim

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// attributes is a JSON object by its names in lower case, because SCIM compares names without regard to
// case (RFC 7643, 2.1).
type attributes map[string]jsontext.Value

// object reads an object.
func object(value jsontext.Value) (attributes, error) {
	var read map[string]jsontext.Value
	if err := json.Unmarshal(value, &read); err != nil {
		return nil, &Fault{invalidSyntax, "an object is expected here"}
	}
	folded := attributes{}
	for name, each := range read {
		lower := strings.ToLower(name)
		if _, twice := folded[lower]; twice {
			return nil, &Fault{invalidSyntax, "an attribute is there twice, written in different cases"}
		}
		folded[lower] = each
	}
	return folded, nil
}

// objects reads a list of objects. A single object is a list of one, because some IDMs leave the
// brackets out.
func objects(value jsontext.Value) ([]attributes, error) {
	values := []jsontext.Value{value}
	if value.Kind() == '[' {
		values = nil
		if err := json.Unmarshal(value, &values); err != nil {
			return nil, &Fault{invalidSyntax, "a list is expected here"}
		}
	}
	list := make([]attributes, len(values))
	for index, each := range values {
		read, err := object(each)
		if err != nil {
			return nil, err
		}
		list[index] = read
	}
	return list, nil
}

// unassigned reports whether a value stands for no value (RFC 7643, 2.5).
func unassigned(value jsontext.Value) bool {
	written := strings.Join(strings.Fields(string(value)), "")
	return written == "" || written == "null" || written == "[]"
}

// text reads a text.
func text(name string, value jsontext.Value) (string, error) {
	var read string
	if err := json.Unmarshal(value, &read); err != nil {
		return "", &Fault{invalidValue, name + " is not a text"}
	}
	return read, nil
}

// truth reads true or false, which some IDMs write as a text and with a capital.
func truth(name string, value jsontext.Value) (bool, error) {
	switch strings.ToLower(strings.Trim(string(value), "\" \t\r\n")) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, &Fault{invalidValue, name + " is neither true nor false"}
}

// reference reads the identifier of another resource. IDMs write it as a text, as an object with value,
// or as a list with one such object.
func reference(name string, value jsontext.Value) (wire.Pseudonym, error) {
	if value.Kind() != '"' {
		found, err := objects(value)
		if err != nil {
			return "", err
		}
		if len(found) != 1 {
			return "", &Fault{invalidValue, name + " is not a single reference"}
		}
		if value = found[0]["value"]; unassigned(value) {
			return "", nil
		}
	}
	read, err := text(name, value)
	return wire.Pseudonym(read), err
}
