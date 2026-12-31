// Which answer of K07 says that somebody may start a workflow.

package checks

import "testing"

func TestAWorkflowIsOfferedOnlyInItsVersionAndAdmitted(t *testing.T) {
	made := workflow{Name: "look", Version: "1.0.0", State: "proposed", Entry: "entry"}
	other := workflow{Name: "other", Version: "1.0.0", State: "admitted", Entry: "another"}
	for name, test := range map[string]struct {
		offered  []workflow
		expected bool
	}{
		"nothing":              {nil, false},
		"the admitted version": {[]workflow{other, {"look", "1.0.0", "admitted", "entry"}}, true},
		"another version":      {[]workflow{{"look", "1.1.0", "admitted", "entry"}}, false},
		"only the proposal":    {[]workflow{made}, false},
		"another workflow":     {[]workflow{other}, false},
	} {
		if found := has(test.offered, made); found != test.expected {
			t.Errorf("%s: %t", name, found)
		}
	}
}
