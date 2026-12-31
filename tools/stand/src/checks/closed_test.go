// Which answers are good while there is no trust kernel, and which are not.

package checks

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

func TestWithoutTheTrustKernelOnlyAHaltCounts(t *testing.T) {
	const tokens = "services/k19-token/src/api/generated/k19.action-token.v1.json"
	use, end := operationOf(t, tokens, "consume"), operationOf(t, tokens, "revoke")
	for name, test := range map[string]struct {
		operation *contract.Operation
		reason    string
		allowed   bool
		fault     bool
	}{
		"a halt":                                  {use, "halted.evidence", true, false},
		"an answer":                               {use, "", true, true},
		"a refusal without a halt":                {use, "invalid.not_found", true, true},
		"a stranger who is only refused":          {use, "forbidden.edge", false, true},
		"what goes on":                            {end, "", true, false},
		"what goes on and finds nothing":          {end, "invalid.not_found", true, false},
		"what goes on and is halted all the same": {end, "halted.evidence", true, false},
		"what goes on for a stranger":             {end, "", false, true},
		"a program that is not ours":              {nil, "", false, true},
	} {
		var refusal *problem.Problem
		if test.reason != "" {
			refusal = answer(t, "k19", test.reason, nil)
		}
		if fault := halted(test.operation, test.allowed, refusal); (fault != nil) != test.fault {
			t.Errorf("%s: %v", name, fault)
		}
	}
}
