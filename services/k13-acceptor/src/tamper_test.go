// The whole unit when somebody has changed what it keeps (K13 LLD 3.3, 7 and 9).

package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// halt returns why the unit takes nothing, as its readiness report says it: "consistency", or something
// else, or nothing.
func (a *acceptor) halt() string {
	a.t.Helper()
	reasons := strings.Join(a.Report().Reasons, " ")
	if strings.Contains(reasons, "consistency") {
		return "consistency"
	}
	return reasons
}

// bundle is the file with the first three entries.
const bundle = "epoch-1/tile/entries/000.p/3"

// alter changes the first entry.
func alter(volume *os.Root, content []byte) error {
	return volume.WriteFile(bundle, bytes.Replace(content, []byte(`"web"`), []byte(`"wep"`), 1), 0o600)
}

// The start looks at the last entry only, so the patrol has to find the change of the first one. Nobody writes
// meanwhile.
func TestChangesInStorageHaltTheUnit(t *testing.T) {
	for name, test := range map[string]struct {
		change func(volume *os.Root, content []byte) error
		// ended says that the entries are in an epoch that has ended.
		ended bool
		// count is the number of entries that the last epoch has at the end.
		count int
	}{
		"an entry that nobody reads":          {alter, false, 4},
		"an entry of an epoch that has ended": {alter, true, 2},
		"entries that are gone": {func(volume *os.Root, _ []byte) error {
			return volume.Remove(bundle)
		}, false, 4},
	} {
		t.Run(name, func(t *testing.T) {
			unit := start(t)
			unit.three(servicetest.Run(t), "first")
			unit.end()
			if test.ended {
				unit.begin(3)
			}
			volume := unit.volume()
			content, err := volume.ReadFile(bundle)
			if err != nil {
				t.Fatal(err)
			}
			if err := test.change(volume, content); err != nil {
				t.Fatal(err)
			}
			unit.run()
			until(t, "consistency", unit.halt)
			if kind := unit.Log.Attribute(t, "a restart does not end this halt", "kind"); kind != "entries" {
				t.Errorf("the unit has noted something about %q", kind)
			}
			unit.end()
			unit.run()
			until(t, "consistency", unit.halt)
			if slices.Contains(unit.Log.Messages(), "entries are taken") {
				t.Error("the unit has taken entries after a restart, although nothing was repaired")
			}
			if said := unit.attempt("late")(); said != "k13.halted.consistency" {
				t.Error(said)
			}
			if err := volume.WriteFile(bundle, content, 0o600); err != nil {
				t.Fatal(err)
			}
			until(t, "written", unit.attempt("late"))
			unit.end()
			chained(t, unit.entries(), test.count)
		})
	}
}
