// From YAML to JSON. A definition uses only what JSON has as well, so that every reader understands it in
// the same way (K07 LLD 2.1).

package definition

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// deepest bounds how many maps and lists lie in each other; a definition needs about eight.
	deepest = 20
	// largest is the largest whole number that every reader of JSON keeps as it is, 2^53 - 1.
	largest = 1<<53 - 1
)

// number is how JSON writes one. YAML has more ways, and not every reader takes them for the same number.
var number = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)

// FromYAML returns the JSON of a definition that somebody has written in YAML. The error is a list of
// Problems with the lines in which they are.
func FromYAML(text []byte) (jsontext.Value, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	var root yaml.Node
	if err := decoder.Decode(&root); errors.Is(err, io.EOF) {
		return nil, Problems{{"text", "is empty"}}
	} else if err != nil {
		return nil, Problems{{"text", strings.TrimPrefix(err.Error(), "yaml: ")}}
	}
	if err := decoder.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, Problems{{"text", "goes on after the end of the definition"}}
	}
	var read reader
	value := read.value(root.Content[0], 0)
	if len(read.found) > 0 {
		return nil, read.found
	}
	return json.Marshal(value)
}

// reader goes through the nodes of a document and collects what JSON does not have.
type reader struct{ found Problems }

// wrong puts a problem on the list.
func (r *reader) wrong(node *yaml.Node, what string) {
	r.found.add(fmt.Sprintf("line %d", node.Line), what)
}

// value returns what a node says.
func (r *reader) value(node *yaml.Node, depth int) any {
	switch {
	case depth > deepest:
		r.wrong(node, "too many maps and lists lie in each other")
		return nil
	case node.Kind == yaml.AliasNode || node.Anchor != "":
		r.wrong(node, "anchors and aliases are not allowed; write it out")
		return nil
	case node.Style&yaml.TaggedStyle != 0:
		r.wrong(node, "tags are not allowed")
		return nil
	case node.Kind == yaml.MappingNode:
		return r.members(node, depth)
	case node.Kind == yaml.SequenceNode:
		list := make([]any, len(node.Content))
		for index, member := range node.Content {
			list[index] = r.value(member, depth+1)
		}
		return list
	}
	return r.scalar(node)
}

// members returns the members of a map.
func (r *reader) members(node *yaml.Node, depth int) map[string]any {
	read := make(map[string]any, len(node.Content)/2)
	for at := 0; at+1 < len(node.Content); at += 2 {
		key := node.Content[at]
		name, isText := r.value(key, depth+1).(string)
		if !isText {
			r.wrong(key, "a name has to be a text")
		} else if _, twice := read[name]; twice {
			r.wrong(key, "the name "+name+" occurs twice")
		}
		read[name] = r.value(node.Content[at+1], depth+1)
	}
	return read
}

// scalar returns a text, a number or a truth value. A date is a text, as in JSON.
func (r *reader) scalar(node *yaml.Node) any {
	switch node.ShortTag() {
	case "!!str", "!!timestamp":
		return node.Value
	case "!!bool":
		return strings.EqualFold(node.Value, "true")
	case "!!int", "!!float":
		return r.number(node)
	case "!!null":
		r.wrong(node, "there is no value")
	default:
		r.wrong(node, "only texts, numbers and truth values are allowed")
	}
	return nil
}

// number returns a number as it is written.
func (r *reader) number(node *yaml.Node) any {
	if !number.MatchString(node.Value) {
		r.wrong(node, "write the number as in JSON, or put the text in quotes")
		return nil
	}
	if !strings.ContainsAny(node.Value, ".eE") {
		if whole, err := strconv.ParseInt(node.Value, 10, 64); err != nil || whole > largest || whole < -largest {
			r.wrong(node, "the number is too large to be kept as it is")
		}
	}
	return jsontext.Value(node.Value)
}
