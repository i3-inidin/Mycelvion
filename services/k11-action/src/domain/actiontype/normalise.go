// The normal form of parameters (K11 LLD 2.2): read, complete, check.

package actiontype

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// largest is the largest number that every reader of JSON keeps (RFC 7493, 2.2).
	largest = 1<<53 - 1
	// longest bounds the text of a number, so that comparing it costs nothing.
	longest = 40
	// maxMembers bounds how many members a fault names.
	maxMembers = 5
)

// Fault says which members do not fit the action type. It never says what stands in them and does not
// repeat a name the sender has made up, so it may go to the agent and into the log.
type Fault struct {
	Members []string
}

// Error implements error.
func (f *Fault) Error() string {
	return "the parameters do not fit the action type: " + strings.Join(f.Members, ", ")
}

// shape is the part of a schema that completing needs: the members, which of them have to be there,
// and what stands for a missing one.
type shape struct {
	Type       any               `json:"type"`
	Properties map[string]*shape `json:"properties"`
	Required   []string          `json:"required"`
	Items      *shape            `json:"items"`
	Default    any               `json:"default"`
}

// Normalise brings declared parameters into the one form in which they are decided, shown, hashed and
// executed, and checks it. target is the target of the declaration. If the sender is wrong, the error
// is a *Fault.
func (t *Type) Normalise(declared []byte, target string) (Parameters, error) {
	// A text is not valid with a member twice or half a character, which two readers could understand
	// differently.
	if text := jsontext.Value(declared); text.Kind() != '{' || !text.IsValid() {
		return Parameters{}, &Fault{Members: []string{"/ is not one JSON object"}}
	}
	if members := t.shape.ambiguous(declared); len(members) > 0 {
		return Parameters{}, &Fault{Members: members}
	}
	var values map[string]any
	if err := json.Unmarshal(declared, &values); err != nil {
		return Parameters{}, fmt.Errorf("read the parameters: %w", err)
	}
	t.shape.complete(values)
	for member := range t.derived {
		if given, found := values[member]; found && given != target {
			return Parameters{}, &Fault{Members: []string{"/" + member + " is not the target"}}
		}
		values[member] = target
	}
	text, err := wire.Canonical(values)
	if err != nil {
		return Parameters{}, fmt.Errorf("write the normal form: %w", err)
	}
	if err := t.schema.CheckDocument(text); err != nil {
		if fault, ok := errors.AsType[*contract.Fault](err); ok {
			return Parameters{}, &Fault{Members: fault.Fields}
		}
		return Parameters{}, err
	}
	return Parameters{kind: t, text: text, values: values}, nil
}

// ambiguous returns the places of numbers that do not keep their value as a double, and of names of
// members with a second form in Unicode.
func (s *shape) ambiguous(text []byte) []string {
	var members []string
	decoder := jsontext.NewDecoder(bytes.NewReader(text))
	for len(members) < maxMembers {
		token, err := decoder.ReadToken()
		if err != nil {
			break // the end; the text has been read once before
		}
		level, length := decoder.StackIndex(decoder.StackDepth())
		isName := level == '{' && length%2 == 1
		switch {
		case token.Kind() == '0' && !exact(token.String()):
			members = append(members, s.place(decoder.StackPointer())+" has a number that a double does not keep")
		case isName && !norm.NFC.IsNormalString(token.String()):
			members = append(members, s.place(decoder.StackPointer())+" has a name that is not in NFC")
		}
	}
	return members
}

// exact reports whether a number means the same to everybody who reads it as a double.
func exact(text string) bool {
	if len(text) > longest {
		return false
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.Abs(number) > largest {
		return false
	}
	if number == 0 {
		mantissa, _, _ := strings.Cut(strings.ToLower(text), "e")
		return !strings.ContainsAny(mantissa, "123456789")
	}
	declared, first := new(big.Rat).SetString(text)
	kept, second := new(big.Rat).SetString(strconv.FormatFloat(number, 'g', -1, 64))
	return first && second && declared.Cmp(kept) == 0
}

// place returns the part of a pointer that the schema knows.
func (s *shape) place(pointer jsontext.Pointer) string {
	var known strings.Builder
	for token := range pointer.Tokens() {
		if s = s.member(token); s == nil {
			break
		}
		known.WriteString("/" + token)
	}
	if known.Len() == 0 {
		return "/"
	}
	return known.String()
}

// member returns the shape of a member of an object or of an entry of a list, nil if the schema says
// nothing about it.
func (s *shape) member(name string) *shape {
	if s == nil {
		return nil
	}
	if found := s.Properties[name]; found != nil {
		return found
	}
	return s.Items
}

// complete brings every text below a value into NFC, leaves out optional members without content and
// puts in the defaults of missing ones.
func (s *shape) complete(value any) any {
	switch value := value.(type) {
	case string:
		return norm.NFC.String(value)
	case []any:
		for index, item := range value {
			value[index] = s.member(strconv.Itoa(index)).complete(item)
		}
	case map[string]any:
		for name, item := range value {
			value[name] = s.member(name).complete(item)
		}
		s.members(value)
	}
	return value
}

// members leaves out and puts in. A member with a default stays as it was declared: without it the
// default would speak for the sender.
func (s *shape) members(object map[string]any) {
	if s == nil {
		return
	}
	for name, member := range s.Properties {
		value, found := object[name]
		switch {
		case !found && member.Default != nil:
			object[name] = member.Default
		case found && member.Default == nil && empty(value) && !slices.Contains(s.Required, name):
			delete(object, name)
		}
	}
}

// texts adds every text below a value to those already found.
func (s *shape) texts(value any, found []string) []string {
	switch value := value.(type) {
	case string:
		found = append(found, value)
	case float64:
		found = append(found, jsontext.Float(value).String())
	case []any:
		for index, item := range value {
			found = s.member(strconv.Itoa(index)).texts(item, found)
		}
	case map[string]any:
		for _, name := range slices.SortedFunc(maps.Keys(value), inUTF16) {
			if s == nil || s.Properties[name] == nil {
				found = append(found, name)
			}
			found = s.member(name).texts(value[name], found)
		}
	}
	return found
}

// inUTF16 compares two names the way RFC 8785 sorts them.
func inUTF16(first, second string) int {
	return slices.Compare(utf16.Encode([]rune(first)), utf16.Encode([]rune(second)))
}

// empty reports whether a value is a text or a list without content.
func empty(value any) bool {
	list, isList := value.([]any)
	return value == "" || isList && len(list) == 0
}
