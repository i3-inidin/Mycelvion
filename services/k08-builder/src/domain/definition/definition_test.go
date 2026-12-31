package definition_test

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
)

// manifest returns the manifest of an agent; changes overwrite its members, and nil removes one.
func manifest(t *testing.T, changes map[string]any) []byte {
	t.Helper()
	made := map[string]any{
		"description": "Answers questions about travel", "instructions": "Answer from the sources only.",
		"models": []string{"large-3"}, "data_classes": []string{"internal"}, "autonomy": "assist",
		"rule_of_two": []string{"sensitive_data"},
	}
	maps.Copy(made, changes)
	maps.DeleteFunc(made, func(_ string, value any) bool { return value == nil })
	encoded, err := json.Marshal(made)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestReadingADefinition(t *testing.T) {
	found, err := definition.Read(manifest(t, map[string]any{
		"tools": []string{"crm.search"}, "max_runtime": "PT10M", "people_related": true,
		"about_people": []string{"availability"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(found.Tools, []string{"crm.search"}) || !found.PeopleRelated ||
		time.Duration(found.MaxRuntime) != 10*time.Minute || found.Autonomy != "assist" {
		t.Errorf("definition %+v", found)
	}
}

func TestReadingWhatIsThereAlready(t *testing.T) {
	found := definition.Known([]byte(`{"tools":["crm.search"],"people_related":true,"models":"large-3",
		"knowledge_spaces":["hand book"],"max_runtime":"PT","other":1}`))
	if !slices.Equal(found.Tools, []string{"crm.search"}) || !found.PeopleRelated || found.Models != nil ||
		found.KnowledgeSpaces != nil || found.MaxRuntime != 0 {
		t.Errorf("definition %+v", found)
	}
}

func TestWhatIsWrongWithAManifest(t *testing.T) {
	for name, one := range map[string]struct {
		changes map[string]any
		problem string
	}{
		"incomplete":           {map[string]any{"instructions": nil, "models": nil}, "lacks instructions and models"},
		"another member":       {map[string]any{"temperature": 1}, "has unknown fields"},
		"a wrong value":        {map[string]any{"autonomy": "boundless"}, "autonomy: not a value"},
		"people without a use": {map[string]any{"people_related": true}, "lacks about_people"},
		"no usable time":       {map[string]any{"max_runtime": "PT"}, "max_runtime: not a"},
		"an assessment of people": {map[string]any{
			"people_related": true, "about_people": []string{"availability", "ranking"},
		}, "nothing on the platform may do ranking"},
	} {
		text := manifest(t, one.changes)
		problems := definition.Problems(text)
		if len(problems) != 1 || !strings.Contains(problems[0], one.problem) {
			t.Errorf("%s: %q", name, problems)
		}
		var refused *refusal.Refusal
		if _, err := definition.Read(text); !errors.As(err, &refused) || refused.Reason != refusal.InvalidManifest {
			t.Errorf("%s: %v", name, err)
		}
	}
	if problems := definition.Problems([]byte(`{}`)); len(problems) != 1 {
		t.Errorf("an empty one: %q", problems)
	}
	if problems := definition.Problems(manifest(t, nil)); problems == nil || len(problems) != 0 {
		t.Errorf("a complete one: %q", problems)
	}
}
