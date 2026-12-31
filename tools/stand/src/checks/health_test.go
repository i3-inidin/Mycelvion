// What a unit has to say when somebody asks how it is, and who asks.

package checks

import (
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

func TestTheHealthOfAUnitDependsOnNobody(t *testing.T) {
	operation, _ := unit.HealthContract.Operation("getUnitHealth")
	for name, test := range map[string]struct {
		reason  string
		allowed bool
		fault   bool
	}{
		"an answer":                                    {"", true, false},
		"an answer to a stranger":                      {"", false, true},
		"a stranger who is refused":                    {"forbidden.edge", false, false},
		"a stranger who is refused for something else": {"halted.evidence", false, true},
		"a halt":                        {"halted.evidence", true, true},
		"a unit that is still starting": {"unavailable.starting", true, true},
	} {
		var refusal *problem.Problem
		if test.reason != "" {
			refusal = answer(t, "k09", test.reason, nil)
		}
		for state, look := range map[string]judge{"with": (&answers{}).judge, "without": halted} {
			if fault := look(operation, test.allowed, refusal); (fault != nil) != test.fault {
				t.Errorf("%s, %s the trust kernel: %v", name, state, fault)
			}
		}
	}
}

// The readiness check of a real installation asks every unit, so the stand does it as well.
func TestEveryUnitIsAskedHowItIs(t *testing.T) {
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	calls := &round{units: units}
	for _, each := range units.Units {
		asking := map[string]bool{}
		for _, call := range calls.edges(each) {
			if asksForHealth(call.operation) {
				asking[call.caller] = allows(call.operation, call.caller)
			}
		}
		strangers := 0
		for _, allowed := range asking {
			if !allowed {
				strangers++
			}
		}
		if !asking["k18-installer"] || len(asking) < 3 || strangers != 1 {
			t.Errorf("%s is asked by %v", each.Workload, asking)
		}
	}
}
