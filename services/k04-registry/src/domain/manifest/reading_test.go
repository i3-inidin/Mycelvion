// Tests of what an agent can read with a tool.

package manifest_test

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/manifest"
)

// onlyReads makes a tool of the smallest one that changes nothing.
var onlyReads = members{"action_types": nil, "outcome": nil, "reads": []members{operation("search", nil)}}

// asks returns the schema of a parameter with a description.
func asks(what string) members {
	return members{
		"type": "object", "additionalProperties": false, "required": []string{"text"},
		"properties": members{"text": members{"type": "string", "description": what}},
	}
}

// operation returns a reading operation with some members changed.
func operation(name string, changes members) members {
	made := members{"name": name, "description": "Looks for messages", "parameters": asks("Words to look for")}
	maps.Copy(made, changes)
	return made
}

func TestAToolSaysWhatAnAgentCanReadWithIt(t *testing.T) {
	own := asks("")
	own["$defs"] = members{"day": members{"type": "string", "format": "date"}}
	own["properties"] = members{"from": members{"$ref": "#/$defs/day"}}
	for name, changes := range map[string]members{
		"a tool that only reads":      onlyReads,
		"one that also acts":          {"reads": []members{operation("search", nil)}},
		"a schema with parts":         {"reads": []members{operation("search", members{"parameters": own})}},
		"the name of an MCP server":   {"reads": []members{operation("Mail_v2.search-All", nil)}},
		"two with the same arguments": {"reads": []members{operation("search", nil), operation("find", nil)}},
	} {
		if _, err := read(t, "tool", changes); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// many returns reading operations that are possible one by one.
func many(count int) []members {
	made := make([]members, count)
	for index := range made {
		made[index] = operation(fmt.Sprintf("search-%d", index), members{"parameters": asks(strings.Repeat("a", 7000))})
	}
	return made
}

func TestReadingOperationsThatAnAgentCannotUseAreRefused(t *testing.T) {
	reads := func(operations ...members) members { return members{"reads": operations} }
	with := func(changes members) members {
		schema := asks("Words")
		maps.Copy(schema, changes)
		return reads(operation("find", nil), operation("search", members{"parameters": schema}))
	}
	for name, wrong := range map[string]struct {
		changes members
		says    string
	}{
		"neither reads nor acts":    {members{"action_types": nil, "outcome": nil}, "lacks reads"},
		"acts without an outcome":   {members{"outcome": nil}, "lacks outcome"},
		"an outcome of nothing":     {members{"action_types": nil, "reads": onlyReads["reads"]}, "lacks action_types"},
		"no operation in the list":  {members{"reads": []members{}}, "reads"},
		"a name with spaces":        {reads(operation("find all", nil)), "reads"},
		"the same name twice":       {reads(operation("find", nil), operation("find", nil)), "find is there twice"},
		"arguments of any kind":     {with(members{"additionalProperties": true}), "reads"},
		"no object":                 {with(members{"type": "array"}), "reads"},
		"a file of the unit":        {with(members{"$ref": "file:///etc/hostname"}), "search: $ref"},
		"a schema with an address":  {with(members{"$id": "https://example.org/a"}), "search: a schema"},
		"a dialect of its own":      {with(members{"$schema": "http://example.org/b"}), "has no $schema"},
		"a schema that is none":     {with(members{"required": "text"}), "parameters of search"},
		"a schema that is too long": {with(asks(strings.Repeat("a", 9000))), "search: 9"},
		"too much together":         {reads(many(10)...), "with search-9"},
	} {
		_, err := read(t, "tool", wrong.changes)
		var fault *manifest.Fault
		if !errors.As(err, &fault) || !strings.Contains(fault.Detail, wrong.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
