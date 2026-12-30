// The smallest document that fits a JSON Schema.

package providertest

import (
	"encoding/json/v2"
	"strings"
)

// maxDepth ends schemas that contain themselves.
const maxDepth = 16

// documentFor returns the smallest document for a schema, always the same one. It knows what the
// schemas of answers and tools use, not all of JSON Schema.
func documentFor(schema map[string]any) string {
	text, err := json.Marshal(smallest(schema, schema, 0), json.Deterministic(true))
	if err != nil {
		panic(err)
	}
	return string(text)
}

// smallest returns a value for a part of a schema.
func smallest(part, root map[string]any, depth int) any {
	if depth > maxDepth {
		return nil
	}
	if value, fixed := part["const"]; fixed {
		return value
	}
	if values, listed := part["enum"].([]any); listed && len(values) > 0 {
		return values[0]
	}
	if reference, refers := part["$ref"].(string); refers {
		return smallest(at(root, reference), root, depth+1)
	}
	for _, word := range []string{"anyOf", "oneOf"} {
		if options, choice := part[word].([]any); choice && len(options) > 0 {
			first, _ := options[0].(map[string]any)
			return smallest(first, root, depth+1)
		}
	}
	return ofKind(part, root, depth)
}

// ofKind returns a value of the type of a schema; without one it is a text.
func ofKind(part, root map[string]any, depth int) any {
	kind := part["type"]
	if several, list := kind.([]any); list && len(several) > 0 {
		kind = several[0]
	}
	switch kind {
	case "object":
		made := map[string]any{}
		properties, _ := part["properties"].(map[string]any)
		required, _ := part["required"].([]any)
		for _, each := range required {
			name, _ := each.(string)
			property, _ := properties[name].(map[string]any)
			made[name] = smallest(property, root, depth+1)
		}
		return made
	case "array":
		items, _ := part["items"].(map[string]any)
		count, _ := part["minItems"].(float64)
		made := []any{}
		for range int(count) {
			made = append(made, smallest(items, root, depth+1))
		}
		return made
	case "integer", "number":
		lowest, _ := part["minimum"].(float64)
		return lowest
	case "boolean":
		return false
	case "null":
		return nil
	}
	length, _ := part["minLength"].(float64)
	return "text" + strings.Repeat("x", max(0, int(length)-len("text")))
}

// at follows a reference inside a schema, such as #/$defs/Name.
func at(root map[string]any, reference string) map[string]any {
	place := root
	for name := range strings.SplitSeq(strings.TrimPrefix(reference, "#/"), "/") {
		place, _ = place[name].(map[string]any)
	}
	return place
}
