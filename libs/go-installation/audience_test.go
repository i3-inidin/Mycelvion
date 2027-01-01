// Tests of who needs tokens for whom.

package installation_test

import (
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

func TestAUnitGetsTokensForWhomItCalls(t *testing.T) {
	loaded, err := load(t, map[string]string{
		"k05-assistant": `{"unit": "k05-assistant", "workload": "k05", "provides": ["k05.assistant.v1"],
			"calls": ["k13.evidence.v1", "k14.halt.v1"]}`,
		"k05-second": `{"unit": "k05-second", "workload": "k05-second", "provides": [], "calls": ["k14.halt.v1"]}`,
		"k05-silent": `{"unit": "k05-silent", "workload": "k05-silent", "provides": [], "calls": []}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	expected := []installation.Audience{
		{Name: "k05", For: []string{"k13", "k14"}}, {Name: "k05-second", For: []string{"k14"}},
	}
	if found := loaded.Audiences(); !reflect.DeepEqual(found, expected) {
		t.Errorf("the units get tokens for %v", found)
	}
	if found := loaded.Reachable("k05-silent").For; !slices.Equal(found, []string{"k13", "k14"}) {
		t.Errorf("the contracts would allow tokens for %q", found)
	}
	if found := loaded.Reachable("k22").For; !slices.Equal(found, []string{"k13"}) {
		t.Errorf("to K22 the contracts would allow tokens for %q", found)
	}
}

// Without K02 in the list nobody could delegate, and without K13 no refusal of somebody would be proven.
func TestTheUnitsOfTheRepositoryGetTheTokensTheyNeed(t *testing.T) {
	loaded, err := installation.Load(os.DirFS(repository))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	for _, each := range loaded.Audiences() {
		found[each.Name] = each.For
		for _, component := range each.For {
			if !slices.Contains(loaded.Reachable(each.Name).For, component) {
				t.Errorf("%s gets tokens for %s, and no contract lets it call that", each.Name, component)
			}
		}
	}
	for name, needed := range map[string][]string{
		"k01": {"k02", "k05", "k09", "k13"}, "k02": {"k03"}, "k05": {"k03", "k09", "k10", "k13"}, "k09-ingest": {"k10"},
	} {
		for _, component := range needed {
			if !slices.Contains(found[name], component) {
				t.Errorf("%s gets tokens only for %q", name, found[name])
			}
		}
	}
}
