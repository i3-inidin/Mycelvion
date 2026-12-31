// Results: the texts and the JSON that expressions give.

package expressions

import (
	"encoding/json/jsontext"
	"fmt"
	"math"
	"strconv"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// largest is the largest whole number that every reader of JSON keeps as it is, 2^53 - 1.
const largest = 1<<53 - 1

// Text returns words or a single value as a text. Numbers are written without an exponent.
func (e *Expression) Text(values Values) (string, error) {
	result, err := e.evaluate(values)
	if err != nil {
		return "", err
	}
	single, err := plain(result)
	if err != nil {
		return "", err
	}
	switch value := single.(type) {
	case string:
		return value, nil
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64), nil
	case int64, bool:
		return fmt.Sprint(value), nil
	}
	return "", fmt.Errorf("%s is no text", result.Type().TypeName())
}

// JSON returns the result as canonical JSON (RFC 8785).
func (e *Expression) JSON(values Values) (jsontext.Value, error) {
	result, err := e.evaluate(values)
	if err != nil {
		return nil, err
	}
	value, err := plain(result)
	if err != nil {
		return nil, err
	}
	return wire.Canonical(value)
}

// plain returns a value of the language as the value that JSON writes. What JSON does not have is an error,
// and so is a number that not every reader keeps as it is.
func plain(value ref.Val) (any, error) {
	switch value := value.(type) {
	case types.String:
		return string(value), nil
	case types.Bool:
		return bool(value), nil
	case types.Null:
		return nil, nil
	case types.Int:
		if value > largest || value < -largest {
			return nil, fmt.Errorf("the number %d is too large to be kept as it is", int64(value))
		}
		return int64(value), nil
	case types.Double:
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, fmt.Errorf("%v is no number", float64(value))
		}
		return float64(value), nil
	case traits.Mapper:
		return plainMap(value)
	case traits.Lister:
		return plainList(value)
	}
	return nil, fmt.Errorf("%s has no form in JSON", value.Type().TypeName())
}

// plainMap returns a map whose names are texts.
func plainMap(from traits.Mapper) (map[string]any, error) {
	members := map[string]any{}
	for names := from.Iterator(); names.HasNext() == types.True; {
		next := names.Next()
		name, isText := next.(types.String)
		if !isText {
			return nil, fmt.Errorf("%s is no name", next.Type().TypeName())
		}
		member, err := plain(from.Get(name))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", string(name), err)
		}
		members[string(name)] = member
	}
	return members, nil
}

// plainList returns a list.
func plainList(from traits.Lister) ([]any, error) {
	list := []any{}
	for members := from.Iterator(); members.HasNext() == types.True; {
		member, err := plain(members.Next())
		if err != nil {
			return nil, err
		}
		list = append(list, member)
	}
	return list, nil
}
