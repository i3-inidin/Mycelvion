// Tests of what the stand reads from the states of its containers.

package containers

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

func TestOnlyAProgramThatAsksForItIsStartedAgain(t *testing.T) {
	program := func(name, reason string) installation.Unit {
		return installation.Unit{
			Name: name, Workload: name, Database: true, Keeper: name,
			Program: &installation.Program{
				Image: "engine:1.0", User: "1000:1000", Port: 6000, Health: "/", Memory: 64, StartAgain: reason,
				Prepares: &installation.Preparation{Image: "tools:1.0", Commands: [][]string{{"/bin/setup"}}},
			},
		}
	}
	asks := map[string]bool{}
	content := composed(t, func(units *installation.Installation) {
		units.Units = append(units.Units, program("k05-hasty", "It does not wait"), program("k05-calm", ""))
		for _, each := range units.Units {
			asks[each.Workload+"-program"] = each.Program != nil && each.Program.StartAgain != ""
		}
	})
	if !asks["k05-hasty-program"] || asks["k05-calm-program"] {
		t.Fatalf("the test knows the wrong programs: %v", asks)
	}
	for name, each := range content.Services {
		if (each.Restart != "") != asks[name] {
			t.Errorf("%s has the rule %q for its end", name, each.Restart)
		}
	}
}

func TestEveryContainerThatDoesNotRunIsNamed(t *testing.T) {
	content := file{Services: map[string]service{
		"k07": {}, "k13": {}, "k16": {}, "k07-temporal-preparing": {Profiles: []string{"preparing"}},
		"k09-search-owner":   {},
		"k09-search-program": {After: map[string]condition{"k09-search-owner": {ended}}},
	}}
	states, err := readStates("k07 exited 1 0\nk13 running 0 0\nk09-search-owner exited 0 0\n" +
		"k09-search-program restarting 137 4\n")
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"k07: its container is exited, with exit code 1",
		"k09-search-program: its container is restarting, with exit code 137",
		"k16: there is no container",
	}
	if found := strings.Split(fmt.Sprint(down(content, states)), "\n"); !slices.Equal(found, expected) {
		t.Errorf("found %q", found)
	}
	for index := range states {
		states[index].status = running
	}
	delete(content.Services, "k16")
	if err := down(content, states); err != nil {
		t.Errorf("everything runs, but: %v", err)
	}
}

func TestAnUnknownFormOfAStateIsAFault(t *testing.T) {
	if states, err := readStates("k13 running\n"); err == nil {
		t.Errorf("read as %+v", states)
	}
}
