package containers

import (
	"os"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

func TestTheReadinessCheckLearnsEveryAddress(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	named := map[string][]string{}
	described := New(units, "/stand", "test", nil).described()
	for _, each := range described["units"].([]map[string]any) {
		named[each["workload"].(string)] = each["addresses"].([]string)
	}
	if len(named) != len(units.Units) {
		t.Errorf("%d units instead of %d", len(named), len(units.Units))
	}
	if got := named[Authority]; !slices.Equal(got, []string{"https://k22:8443"}) {
		t.Errorf("K22 answers at %q", got)
	}
	nodes := []string{"https://k14:8443", "https://k14-1:8443", "https://k14-2:8443", "https://k14-3:8443"}
	if got := named["k14"]; !slices.Equal(got, nodes) {
		t.Errorf("K14 answers at %q", got)
	}
}

func TestTheReadinessCheckRunsOnlyWhenItIsAskedFor(t *testing.T) {
	check := composed(t, func(*installation.Installation) {}).Services[checker]
	if len(check.Profiles) != 1 || check.Image != "mycelvion/k18-installer:test" {
		t.Errorf("%+v", check)
	}
}
