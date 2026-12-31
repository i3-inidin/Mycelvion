// Tests of the policy sets of areas in the running unit: what people get as an answer, what is in the
// evidence chain, and what the other components hear.

package main

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

func TestEveryStepIsProvenAndHeard(t *testing.T) {
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k03", Publishes: api.Events, Watches: watched},
		transport.Unit{Workload: "k01", Follows: []transport.Follow{{Provider: api.Events, Subject: policies}}})
	stage := administrators(t, kernel, carrier.Settings())
	heard := listens(t, kernel, carrier)

	proposed, refused := stage.propose("first", proposal())
	if refused.Code != "" || proposed.Version != 1 || proposed.ProposedBy != anna {
		t.Fatalf("proposed %+v, %s", proposed, refused.Code)
	}
	if _, refused := stage.settle(anna, "approvePolicySet", 1); refused.Code != "k03.conflict.second_person" {
		t.Errorf("the proposer approves: %q", refused.Code)
	}
	approved, _ := stage.settle(bob, "approvePolicySet", 1)
	if approved.ApprovedBy != bob {
		t.Errorf("approved %+v", approved)
	}
	ended, _ := stage.settle(bob, "rejectPolicySet", 1)

	for index, step := range []struct {
		set   policySet
		state string
		by    wire.Pseudonym
	}{{proposed, "proposed", anna}, {approved, "approved", bob}, {ended, "rejected", bob}} {
		if step.set.State != step.state {
			t.Errorf("version 1 is %q after the step to %s", step.set.State, step.state)
		}
		stage.proves(index, step.by, step.state)
		hears(t, heard, step.set)
	}
}

func TestARepeatedProposalIsOneVersion(t *testing.T) {
	stage := administrators(t, trusttest.New(t), nil)
	first, refused := stage.propose("one", proposal())
	if refused.Code != "" {
		t.Fatal(refused.Code)
	}
	if again, refused := stage.propose("one", proposal()); again != first {
		t.Errorf("the repeat got %+v, %s", again, refused.Code)
	}
	if entries := stage.Chain.Entries("k03.policy-set"); len(entries) != 1 {
		t.Errorf("%d entries for one proposal", len(entries))
	}
	another := proposal()
	another["disabled_defaults"] = []string{}
	if _, refused := stage.propose("one", another); refused.Code != "k03.conflict.idempotency" {
		t.Errorf("another proposal with the same key: %q", refused.Code)
	}
	stage.Chain.Fail("halted.provider")
	if _, refused := stage.propose("two", proposal()); refused.Code != "k03.halted.evidence" {
		t.Errorf("a proposal without evidence: %q", refused.Code)
	}
	stage.Chain.Fail("")
	if second, refused := stage.propose("two", proposal()); second.Version != 2 {
		t.Errorf("a proposal cannot be sent again after a failure: %+v, %s", second, refused.Code)
	}
}

func TestAdministratorsSeeTheSetsOfTheirArea(t *testing.T) {
	stage := administrators(t, trusttest.New(t), nil)
	if _, refused := stage.propose("one", proposal()); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	var listed []policySet
	if refused := stage.manage(bob, "listPolicySets", client.Input{}, &listed); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	var names []string
	for _, each := range listed {
		names = append(names, each.Tier+" "+each.Set+" "+each.State)
	}
	if !slices.Equal(names, []string{"baseline baseline active", "default default active", "area sales proposed"}) {
		t.Errorf("sets %v", names)
	}
	for _, each := range listed {
		var content struct {
			Set      policySet `json:"set"`
			Policies string    `json:"policies"`
			Tests    []any     `json:"tests"`
		}
		refused := stage.manage(bob, "getPolicySet", of(each.Set, each.Version), &content)
		if refused.Code != "" || content.Set != each || len(content.Tests) == 0 ||
			!strings.Contains(content.Policies, `@id("`+each.Set+".") {
			t.Errorf("content of %s: %+v, %s", each.Set, content.Set, refused.Code)
		}
	}
	if refused := stage.manage(bob, "getPolicySet", of("sales", 7), nil); refused.Code != "k03.invalid.not_found" {
		t.Errorf("a version that does not exist: %q", refused.Code)
	}
	// Whoever may not read a set does not learn either whether it has a version.
	for _, version := range []int{1, 7} {
		refused := stage.manage(stranger, "getPolicySet", of("sales", version), nil)
		if refused.Code != "k03.forbidden.denied" {
			t.Errorf("a stranger asks for version %d: %q", version, refused.Code)
		}
	}
}

func TestK02LearnsWhetherAVersionIsInForce(t *testing.T) {
	stage := administrators(t, trusttest.New(t), nil)
	if _, refused := stage.propose("one", proposal()); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	baseline := product.Baseline.Version
	ask := func(caller string, input client.Input) (map[string]any, string) {
		t.Helper()
		var answer map[string]any
		calls := stage.Client(caller, decision.Provider(stage.address), nil)
		_, err := calls.Call(under(t, "system.provisioning"), "policySetState", input, &answer)
		if received, refused := client.Received(err); refused {
			return nil, received.Code
		}
		if err != nil {
			t.Fatal(err)
		}
		delete(answer, "hash")
		return answer, ""
	}
	for name, test := range map[string]struct {
		input    client.Input
		expected map[string]any
	}{
		"a proposal": {of("sales", 1), map[string]any{
			"set": "sales", "tier": "area", "area": "sales", "version": 1.0, "state": "proposed",
		}},
		"a shipped set": {of("baseline", baseline), map[string]any{
			"set": "baseline", "tier": "baseline", "version": float64(baseline), "state": "active",
		}},
	} {
		if answer, refused := ask("k02", test.input); refused != "" || !maps.Equal(answer, test.expected) {
			t.Errorf("%s: %v, %s", name, answer, refused)
		}
	}
	if _, refused := ask("k02", of("sales", 7)); refused != "k03.invalid.not_found" {
		t.Errorf("a version that does not exist: %q", refused)
	}
	if _, refused := ask("k09", of("sales", 1)); refused != "k03.forbidden.edge" {
		t.Errorf("another component asks: %q", refused)
	}
}

func TestAProposerLearnsWhatIsWrong(t *testing.T) {
	stage := administrators(t, trusttest.New(t), nil)
	broken := proposal()
	broken["disabled_defaults"] = []string{"default.none"}
	_, refused := stage.propose("one", broken)
	if refused.Code != "k03.invalid.policy_set" || refused.Detail != "default.none is no rule of the default tier" {
		t.Errorf("refused with %q: %q", refused.Code, refused.Detail)
	}
	if entries := stage.Chain.Entries("k03.policy-set"); len(entries) != 0 {
		t.Errorf("%d entries for a set that was never stored", len(entries))
	}
}

func TestDecisionsGoOnWithoutTheDatabase(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	storetest.Outage(t, func() {
		decided, err := stage.asks(anna).Decide(under(t, answering), decision.Question{
			Action: "read", Resource: document("doc-1", "g-team"),
		})
		if err != nil || !decided.Allowed() {
			t.Errorf("decision %+v, %v", decided, err)
		}
		refused := stage.manage(anna, "listPolicySets", client.Input{}, nil)
		if refused.Code != "k03.unavailable.provider" {
			t.Errorf("the sets without the database: %q", refused.Code)
		}
		report := stage.unit.Report()
		missed := slices.ContainsFunc(report.Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "database: ")
		})
		if !report.Ready || !missed {
			t.Errorf("health %+v", report)
		}
	})
}
