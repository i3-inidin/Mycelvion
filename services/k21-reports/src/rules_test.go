// Tests of the rules in force: from the configuration, from people, and with their proof (K21 LLD 2.1).

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// rules returns the rules in force by their ID, as soon as there are any.
func (s *stage) rules() map[string]rules.InForce {
	s.t.Helper()
	found := map[string]rules.InForce{}
	s.wait("rules in force", func() bool {
		var listed []rules.InForce
		s.must(request{by: admin, operation: "listRules"}, &listed)
		for _, each := range listed {
			found[each.Rule.ID] = each
		}
		return len(listed) > 0
	})
	return found
}

// proven returns the last proof about a rule.
func (s *stage) proven(id string) map[string]any {
	s.t.Helper()
	for _, each := range slices.Backward(s.Chain.Entries("k21.rule")) {
		if found := fields(s.t, each); found["rule"] == id {
			return found
		}
	}
	return nil
}

// proposal returns a rule that a person could propose.
func proposal(id string) map[string]any {
	return map[string]any{
		"id": id, "pattern": map[string]any{"kind": "content_rejected", "threshold": 5}, "severity": "high",
		"consequences": []string{"notify"},
	}
}

func TestTheRulesOfTheConfigurationComeIntoForceWithTheirProof(t *testing.T) {
	stage := start(t)
	found := stage.rules()
	product, own := found["probe-failed"], found["action-without-receipt-halt"]
	if product.Origin != rules.Product || product.State != rules.Active || product.Version != 1 ||
		product.Since.IsZero() || !slices.Contains(product.Rule.Consequences, rules.Halt) {
		t.Errorf("a rule of the product %+v", product)
	}
	if own.Origin != rules.Installation || own.State != rules.Active {
		t.Errorf("a rule of the installation %+v", own)
	}
	if proofs := stage.Chain.Entries("k21.rule"); len(proofs) != len(found) {
		t.Errorf("%d proofs of %d rules", len(proofs), len(found))
	}
	content, err := wire.Canonical(own.Rule)
	if err != nil {
		t.Fatal(err)
	}
	proof := stage.proven(own.Rule.ID)
	if proof["content_hash"] != string(wire.SHA256(content)) || proof["origin"] != "installation" ||
		proof["state"] != "active" || proof["version"] != float64(1) {
		t.Errorf("proof %v", proof)
	}
}

func TestOnlyWhatIsDifferentGetsANewVersionAtTheNextStart(t *testing.T) {
	kernel := trusttest.New(t)
	settings := storetest.Settings(t, kernel.Installation)
	before := begin(t, kernel, settings)
	proofs := len(before.rules())
	before.must(request{by: admin, operation: "proposeRule", body: proposal("mine")}, nil)
	if err := before.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	settings["CONFIGURATION_FILE"] = written(t, `{}`)
	after := begin(t, kernel, settings)
	after.wait("the rule of the product", func() bool {
		return after.rules()["action-without-receipt-halt"].Origin == rules.Product
	})
	found := after.rules()
	if changed := found["action-without-receipt-halt"]; changed.Version != 2 || changed.State != rules.Shadow {
		t.Errorf("the rule that the installation had changed %+v", changed)
	}
	if kept := found["probe-failed"]; kept.Version != 1 {
		t.Errorf("a rule nobody changed %+v", kept)
	}
	if mine := found["mine"]; mine.Origin != rules.Proposal {
		t.Errorf("the proposal %+v", mine)
	}
	if made := len(kernel.Chain.Entries("k21.rule")); made != proofs+2 {
		t.Errorf("%d proofs after %d, a proposal and one change", made, proofs)
	}
}

func TestAProposedRuleWatches(t *testing.T) {
	stage := start(t)
	stage.rules()
	wanted := request{by: admin, operation: "proposeRule", body: proposal("many-rejections"), key: "one"}
	var made, again rules.InForce
	stage.must(wanted, &made)
	stage.must(wanted, &again)
	if made.State != rules.Shadow || made.Origin != rules.Proposal || made.Version != 1 || again.Version != 1 ||
		made.Rule.Pattern.WindowHours != 24 || made.Rule.Pattern.Source != "k11" {
		t.Errorf("proposed %+v and again %+v", made, again)
	}
	if found := stage.rules()["many-rejections"]; found.State != rules.Shadow {
		t.Errorf("in force %+v", found)
	}
	if proof := stage.proven("many-rejections"); proof["origin"] != "proposal" || proof["state"] != "shadow" {
		t.Errorf("proof %v", proof)
	}
	wanted.key = "two"
	stage.must(wanted, &again)
	if again.Version != 2 {
		t.Errorf("a new proposal with the same ID %+v", again)
	}
}

func TestARuleThatCannotWorkIsRefused(t *testing.T) {
	stage := start(t)
	stage.rules()
	impossible := proposal("impossible")
	impossible["consequences"], impossible["halt_scope"] = []string{"halt"}, "tool"
	for name, one := range map[string]struct {
		body map[string]any
		code string
	}{
		"a halt of something the signals never name": {impossible, "invalid.rule"},
		"the ID of a rule of the product":            {proposal("probe-failed"), "conflict.rule_exists"},
	} {
		if code := stage.do(request{by: admin, operation: "proposeRule", body: one.body}, nil); code != one.code {
			t.Errorf("%s: %q", name, code)
		}
	}
	if stage.proven("impossible") != nil {
		t.Error("a refused rule is in the evidence chain")
	}
}

func TestOperationsSetsTheRulesAndAuditorsReadThem(t *testing.T) {
	stage := start(t)
	stage.rules()
	for who, may := range map[wire.Pseudonym][2]string{
		admin: {"", ""}, auditor: {"", "forbidden.denied"}, colleague: {"forbidden.denied", "forbidden.denied"},
	} {
		read := stage.do(request{by: who, operation: "listRules"}, nil)
		proposed := stage.do(request{by: who, operation: "proposeRule", body: proposal("of-" + string(who[2:4]))}, nil)
		if read != may[0] || proposed != may[1] {
			t.Errorf("%s reads %q and proposes %q", who, read, proposed)
		}
	}
}

func TestWithoutProofNoRuleChanges(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Chain.Fail("halted.provider")
	stage := begin(t, kernel, storetest.Settings(t, kernel.Installation))
	waits := func() bool {
		return slices.ContainsFunc(stage.unit.Report().Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "rules of the configuration")
		})
	}
	stage.wait("the notice", waits)
	kernel.Chain.Fail("")
	stage.rules()
	stage.wait("the end of the notice", func() bool { return !waits() })
	kernel.Chain.Fail("halted.provider")
	code := stage.do(request{by: admin, operation: "proposeRule", body: proposal("mine")}, nil)
	if code != "halted.evidence" {
		t.Errorf("a proposal without the evidence chain: %q", code)
	}
	kernel.Chain.Fail("")
	if _, proposed := stage.rules()["mine"]; proposed {
		t.Error("a rule watches without its proof")
	}
}
