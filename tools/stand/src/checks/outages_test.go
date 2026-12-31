// The outages fit the platform that they happen to.

package checks

import (
	"os"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

func TestEveryOutageNamesPartsThatExist(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	probes := []string{asking, changing, signing, wrapping}
	places := []string{containers.Database, containers.Events, containers.Provider}
	for _, unit := range units.Units {
		places = append(places, unit.Places()...)
	}
	for _, each := range append(outages, strangers(units)) {
		for _, place := range each.away {
			if !slices.Contains(places, place) {
				t.Errorf("%s: there is no container %s", each.name, place)
			}
		}
		for name, within := range each.stops {
			if !slices.Contains(probes, name) {
				t.Errorf("%s: there is no probe %s", each.name, name)
			}
			if within+slack >= each.lasts {
				t.Errorf("%s is too short to see that the probe %s stops", each.name, name)
			}
		}
	}
}

func TestStrangersAreWhatNoProbeNeeds(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	gone := strangers(units)
	for _, place := range []string{"k02", "k03", "k10", "k13", "k14-1", "k18", "k22"} {
		if slices.Contains(gone.away, place) {
			t.Errorf("%s goes away with what nobody needs", place)
		}
	}
	for _, place := range []string{"k01", "k05", "k13-checkpoint", "k15-collector", "k18-features"} {
		if !slices.Contains(gone.away, place) {
			t.Errorf("%s stays although no probe needs it", place)
		}
	}
}
