// Tests of the exports against the registry of the holders.

package exports

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
)

// Whoever adds an export to the registry gives this unit the contract too. Otherwise it does not start.
func TestTheUnitKnowsEveryExportOfTheRegistry(t *testing.T) {
	addresses := map[string]string{}
	var wanted, found []string
	for _, each := range holders.All() {
		if each.Export != nil {
			addresses[each.Component] = "https://" + each.Component
			wanted = append(wanted, each.Component+" "+addresses[each.Component])
		}
	}
	connect := func(provider client.Provider) *client.Client {
		found = append(found, provider.Workload+" "+provider.Address)
		return nil
	}
	made, err := New(holders.All(), addresses, connect)
	if err != nil || !slices.Equal(found, wanted) || len(made.sources) != len(wanted) {
		t.Errorf("connected to %q instead of %q: %v", found, wanted, err)
	}
	for name, each := range map[string]holders.Export{
		"a contract that is not here":            {Contract: "k07.runs.v1", Operation: "exportRuns"},
		"an operation that the contract has not": {Contract: "k16.budget.v1", Operation: "exportRuns"},
	} {
		if _, err := New([]holders.Holder{{Component: "k07", Export: &each}}, addresses, connect); err == nil {
			t.Errorf("%s is no error", name)
		}
	}
}
