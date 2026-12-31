// Fields: the values that a run is started with, that an agent extracts and that a person fills in.

package definition

import (
	"encoding/json/jsontext"
	"regexp"
	"regexp/syntax"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// Object has exactly the members that are described.
type Object struct {
	Type        string           `json:"type"`
	Description string           `json:"description,omitzero"`
	Required    []string         `json:"required,omitzero"`
	Properties  map[string]Field `json:"properties"`
}

// Field describes one value, in the words of JSON Schema.
type Field struct {
	Title       string           `json:"title,omitzero"`
	Description string           `json:"description,omitzero"`
	Type        string           `json:"type"`
	Format      string           `json:"format,omitzero"`
	Pattern     string           `json:"pattern,omitzero"`
	Enum        []jsontext.Value `json:"enum,omitzero"`
	Minimum     jsontext.Value   `json:"minimum,omitzero"`
	Maximum     jsontext.Value   `json:"maximum,omitzero"`
	MaxLength   int              `json:"maxLength,omitzero"`
}

// Free reports whether somebody can write there what they like. Such a text goes only to an agent or to a
// person, because it can say anything, also to an agent (K07 LLD 4).
func (f Field) Free() bool {
	return f.Type == "string" && len(f.Enum) == 0 && f.Format == "" && !whole(f.Pattern)
}

// kind says what an expression gets when it reads the field.
func (f Field) kind() expressions.Kind {
	switch {
	case f.Type == "integer":
		return expressions.Whole
	case f.Type == "number":
		return expressions.Number
	case f.Type == "boolean":
		return expressions.Truth
	case f.Free():
		return expressions.FreeText
	}
	return expressions.Text
}

// seen returns what expressions see of an object that they find under a path.
func (o Object) seen(path string) *expressions.Object {
	members := make(map[string]expressions.Member, len(o.Properties))
	for name, field := range o.Properties {
		members[name] = expressions.Member{Kind: field.kind(), Maybe: !slices.Contains(o.Required, name)}
	}
	return &expressions.Object{Path: path, Members: members}
}

// whole reports whether a pattern describes a text from its beginning to its end. ^a|b$ does not: it fits
// every text that begins with a.
func whole(pattern string) bool {
	read, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil || read.Op != syntax.OpConcat {
		return false
	}
	return read.Sub[0].Op == syntax.OpBeginText && read.Sub[len(read.Sub)-1].Op == syntax.OpEndText
}

// check checks what the contract cannot say about a field.
func (f Field) check(place string, found *Problems) {
	if _, err := regexp.Compile(f.Pattern); err != nil {
		found.add(place+"/pattern", err.Error())
	}
}

// check checks what the contract cannot say about an object. structured says that no free text may fit.
func (o Object) check(place string, structured bool, found *Problems) {
	for _, name := range names(o.Properties) {
		field := o.Properties[name]
		at := place + "/properties/" + name
		field.check(at, found)
		if structured && field.Free() {
			found.add(at, "any text fits; it needs a list, a format or a pattern for the whole text, e.g. ^(a|b)$")
		}
	}
	for index, name := range o.Required {
		if _, there := o.Properties[name]; !there {
			found.add(place+"/required", "there is no member "+name)
		} else if slices.Contains(o.Required[:index], name) {
			found.add(place+"/required", "names "+name+" twice")
		}
	}
}
