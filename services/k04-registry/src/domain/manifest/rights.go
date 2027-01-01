// What a manifest gives: patch versions change nothing but text that no agent reads (K04 LLD 2.2).

package manifest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
)

// texts are the members of each kind that give nobody a right. A skill has none: its text is all there
// is to review (K04 LLD 4). Neither has a tool: an agent reads what it says about itself and about its reading
// operations, and a changed description can lead an agent astray.
var texts = map[string][]string{
	"agent":           {"description", "instructions"},
	"tool":            {},
	"knowledge_space": {"description"},
	"model":           {"description", "model_card"},
	"app":             {"description"},
	"workflow":        {"description", "version"},
}

// SameRights says whether two manifests of a kind differ in nothing but text. Both are canonical JSON,
// so equal members have equal bytes; the order of a list counts.
func SameRights(kind string, before, after jsontext.Value) (bool, error) {
	free, compares := texts[kind]
	if !compares {
		return false, nil
	}
	var parts [2]map[string]jsontext.Value
	for index, manifest := range []jsontext.Value{before, after} {
		if err := json.Unmarshal(manifest, &parts[index]); err != nil {
			return false, fmt.Errorf("compare manifests: %w", err)
		}
		maps.DeleteFunc(parts[index], func(name string, _ jsontext.Value) bool { return slices.Contains(free, name) })
	}
	return maps.EqualFunc(parts[0], parts[1], func(one, other jsontext.Value) bool {
		return bytes.Equal(one, other)
	}), nil
}
