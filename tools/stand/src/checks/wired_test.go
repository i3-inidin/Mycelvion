// Which answers show that a connection works, and which do not.

package checks

import (
	"encoding/json/v2"
	"io/fs"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// operationOf returns an operation of a contract that a service of this repository provides.
func operationOf(t *testing.T, path, id string) *contract.Operation {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS("../../../.."), path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := contract.Load(text)
	if err != nil {
		t.Fatal(err)
	}
	operation, found := loaded.Operation(id)
	if !found {
		t.Fatalf("%s has no operation %s", path, id)
	}
	return operation
}

// answer returns the problem of a component, as it comes back from it.
func answer(t *testing.T, component, reason string, evidence *wire.EvidenceRef) *problem.Problem {
	t.Helper()
	text, err := json.Marshal(problem.Shared(component).New(reason))
	if err != nil {
		t.Fatal(err)
	}
	received := &problem.Problem{}
	if err := json.Unmarshal(text, received); err != nil {
		t.Fatal(err)
	}
	received.Evidence = evidence
	return received
}

func TestOnlyAnAnswerOfTheUnitItselfCounts(t *testing.T) {
	entry := &wire.EvidenceRef{Sequence: 7}
	operation := operationOf(t, "libs/go-trust/evidence/generated/k13.evidence.v1.json", "searchEntries")
	for name, test := range map[string]struct {
		reason   string
		allowed  bool
		evidence *wire.EvidenceRef
		fault    bool
	}{
		"a denial with its entry":        {"forbidden.denied", true, entry, false},
		"a denial without an entry":      {"forbidden.denied", true, nil, true},
		"something that is not there":    {"invalid.not_found", true, nil, false},
		"something that is not built":    {"unavailable.not_built", true, entry, false},
		"a halt without evidence":        {"halted.evidence", true, nil, true},
		"a provider that is missing":     {"unavailable.provider", true, nil, true},
		"an error inside the unit":       {"internal.unexpected", true, entry, true},
		"a caller that nobody knows":     {"forbidden.identity", true, entry, true},
		"a caller who is refused":        {"forbidden.edge", true, entry, true},
		"a stranger who is refused":      {"forbidden.edge", false, entry, false},
		"a stranger without an entry":    {"forbidden.edge", false, nil, true},
		"a stranger who gets a decision": {"forbidden.denied", false, entry, true},
	} {
		found := &answers{unbuilt: map[string]bool{}}
		fault := found.judge(operation, test.allowed, answer(t, "k13", test.reason, test.evidence))
		if (fault != nil) != test.fault {
			t.Errorf("%s: %v", name, fault)
		}
		if unbuilt := test.reason == "unavailable.not_built"; found.unbuilt["k13 searchEntries"] != unbuilt {
			t.Errorf("%s: the operations %v are not built", name, found.unbuilt)
		}
	}
	found := &answers{}
	push := operationOf(t, "libs/go-trust/tokens/generated/k02.identity.v1.json", "pushAuthorization")
	if fault := found.judge(push, true, answer(t, "k02", "forbidden.identity", entry)); fault != nil {
		t.Errorf("a request that names another client: %v", fault)
	}
	if fault := found.judge(push, true, answer(t, "k02", "forbidden.edge", entry)); fault == nil {
		t.Error("K02 may refuse K01 at the beginning of a sign-in")
	}
	if fault := found.judge(operation, true, nil); fault != nil {
		t.Errorf("a unit that does what was asked: %v", fault)
	}
	if fault := found.judge(operation, false, nil); fault == nil {
		t.Error("a unit may do what a stranger wants")
	}
}
