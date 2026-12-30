package rules

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// version returns a version of a rule about blocks.
func version(id string, number int, state State, origin Origin) InForce {
	made := inForce(id, state, blocks(1, 24), Low, Notify)
	made.Version, made.Origin = number, origin
	return made
}

func TestOnlyRulesThatDifferGetANewVersion(t *testing.T) {
	same, watching := version("same", 4, Active, Product), version("other", 2, Shadow, Product)
	back, gone := version("back", 5, Retired, Installation), version("gone", 1, Active, Installation)
	proposed, taken := version("proposed", 1, Shadow, Proposal), version("taken", 3, Shadow, Proposal)
	active := watching.Setting
	active.State = Active
	again, adopted := back.Setting, taken.Setting
	again.State, adopted.Origin = Active, Installation
	fresh := version("new", 0, Active, Installation).Setting
	latest := []InForce{same, watching, back, gone, proposed, taken}

	changes := Revise(latest, []Setting{same.Setting, active, again, adopted, fresh}, noon)
	var got []string
	for _, each := range changes {
		got = append(got, each.Name()+" "+string(each.State)+" "+string(each.Origin))
		if each.Since != wire.At(noon) {
			t.Errorf("%s since %s", each.Name(), each.Since)
		}
	}
	want := []string{
		"other@3 active product", "back@6 active installation", "taken@4 shadow installation",
		"new@1 active installation", "gone@1 retired installation",
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes %q", got)
	}
}

func TestTheSameRulesChangeNothing(t *testing.T) {
	first := version("one", 1, Active, Product)
	stored := first
	stored.Rule.Consequences = append([]Consequence{}, first.Rule.Consequences...)
	if changes := Revise([]InForce{stored}, []Setting{first.Setting}, noon); len(changes) != 0 {
		t.Errorf("changes %+v", changes)
	}
	changed := first.Setting
	changed.Rule.Pattern.Threshold = 2
	if changes := Revise([]InForce{stored}, []Setting{changed}, noon); len(changes) != 1 || changes[0].Version != 2 {
		t.Errorf("another threshold: %+v", changes)
	}
}
