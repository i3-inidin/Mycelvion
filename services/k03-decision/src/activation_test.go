// Tests of how a policy set comes into force in the running unit, with two instances of it.

package main

import (
	"crypto/rand"
	"encoding/json/jsontext"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
)

// approve leads a set to its approval and returns the steps.
func (s *stage) approve(content map[string]any) []policySet {
	s.t.Helper()
	made, refused := s.propose(rand.Text(), content)
	if refused.Code != "" {
		s.t.Fatal(refused.Code, refused.Detail)
	}
	approved, refused := s.settle(bob, "approvePolicySet", made.Version)
	if refused.Code != "" {
		s.t.Fatal(refused.Code)
	}
	return []policySet{made, approved}
}

// activate lets Bob change the rules in force with a version of the set sales.
func (s *stage) activate(version int, mode string) (policySet, problem.Problem) {
	s.t.Helper()
	var activated policySet
	refused := s.manage(bob, "activatePolicySet", client.Input{
		Path: map[string]string{"set": "sales"}, Body: map[string]any{"version": version, "mode": mode},
	}, &activated)
	return activated, refused
}

// answer returns what Anna gets who wants to read a document that only a rule of the set sales opens to her:
// allow, deny, or the code of a halt.
func (s *stage) answer() string {
	s.t.Helper()
	asked := decision.Question{Action: "read", Resource: document("doc-1", "g-other")}
	asked.Resource.Attributes["area"] = "sales"
	calls := s.calls("k09", callctx.Token{Subject: anna, Area: "sales"})
	decided, err := decision.NewClient(calls, servicetest.Catalogue(s.t, "k09")).Decide(under(s.t, answering), asked)
	switch received, isHalt := client.Received(err); {
	case isHalt:
		return received.Code
	case err != nil:
		s.t.Fatal(err)
	case decided.Allowed():
		return "allow"
	}
	return "deny"
}

// reads reports whether Anna may read that document.
func (s *stage) reads() bool {
	s.t.Helper()
	got := s.answer()
	if got != "allow" && got != "deny" {
		s.t.Fatal(got)
	}
	return got == "allow"
}

// ends checks the entry after a switch: the unit says there which version is in force now, once for all its
// instances and in the run of the switch.
func (s *stage) ends(index int, activated policySet) {
	s.t.Helper()
	s.proves(index+1, "", "in_force")
	entries := s.Chain.Entries("k03.policy-set")
	fields := fieldsOf(s.t, entries[index+1])
	if fields["switch_ref"] != string(activated.Evidence.Hash) || fields["version"] != float64(activated.Version) ||
		entries[index+1].Run != entries[index].Run {
		s.t.Errorf("the end of the switch to version %d is %v", activated.Version, fields)
	}
}

// salespeople runs the unit with two policy administrators, of whom Anna also sells.
func salespeople(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *stage {
	t.Helper()
	made := administrators(t, kernel, settings)
	made.directory.change(anna, "groups", []string{"policy-admins", "sales-team"})
	return made
}

// closed returns a second version of the set sales: without the rule of the first one.
func closed() map[string]any {
	content := proposal()
	content["policies"], content["based_on"] = "", 1
	for _, test := range content["tests"].([]map[string]any) {
		test["expected"] = "deny"
	}
	return content
}

// When somebody has put a version into force, no instance decides by the old rules any more. The others
// hear of it a moment later.
func TestEveryInstanceDecidesByTheNewRules(t *testing.T) {
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k03", Publishes: api.Events, Watches: watched},
		transport.Unit{Workload: "k01", Follows: []transport.Follow{{Provider: api.Events, Subject: policies}}})
	first := salespeople(t, kernel, carrier.Settings())
	second, heard := first.another(), listens(t, kernel, carrier)
	if first.reads() || second.reads() {
		t.Fatal("Anna may read before there is a rule for it")
	}
	entries := 0
	for _, step := range []struct {
		// content is proposed and approved first, unless the version was in force before.
		content map[string]any
		version int
		mode    string
		reads   bool
	}{{proposal(), 1, "active", true}, {closed(), 2, "active", false}, {nil, 1, "rollback", true}} {
		if step.content != nil {
			for _, each := range first.approve(step.content) {
				hears(t, heard, each)
				entries++
			}
		}
		activated, refused := second.activate(step.version, step.mode)
		if refused.Code != "" || activated.State != "active" || activated.Version != step.version {
			t.Fatalf("%s of version %d: %+v, %s", step.mode, step.version, activated, refused.Code)
		}
		if first.reads() != step.reads || second.reads() != step.reads {
			t.Errorf("after the %s of version %d an instance decides by the old rules", step.mode, step.version)
		}
		first.proves(entries, bob, step.mode)
		first.ends(entries, activated)
		entries += 2
		hears(t, heard, activated)
	}
	first.signed(1)
}

// signed checks that K03 has signed what the contract says about a version of the set sales.
func (s *stage) signed(version int) {
	s.t.Helper()
	var content struct {
		Set struct {
			Hash      wire.Hash      `json:"hash"`
			Signature jsontext.Value `json:"signature"`
		} `json:"set"`
	}
	if refused := s.manage(anna, "getPolicySet", of("sales", version), &content); refused.Code != "" {
		s.t.Fatal(refused.Code)
	}
	signature, err := jose.ParseSignatureSet(content.Set.Signature)
	if err != nil {
		s.t.Fatal(err)
	}
	statement, err := wire.Canonical(map[string]any{
		"set": "sales", "area": "sales", "version": version, "hash": content.Set.Hash,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	vault := keys.NewService(s.Client("k03", keys.Provider(s.Vault.Address), nil), api.Catalogue)
	known, err := vault.KeySet(s.t.Context(), "k03.policy")
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := signature.Verify(statement, jose.KeysOf(known, "k03.policy")); err != nil {
		s.t.Errorf("signature of version %d: %v", version, err)
	}
}

func TestInstancesComeAndGo(t *testing.T) {
	first := salespeople(t, trusttest.New(t), nil)
	second := first.another()
	first.approve(proposal())
	if err := second.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	// Nobody waits for the one that has left, and the next one starts with the rules in force.
	if _, refused := first.activate(1, "active"); refused.Code != "" {
		t.Fatal(refused.Code)
	}
	if !first.another().reads() {
		t.Error("an instance starts without the rules in force")
	}
}

func TestWithoutItsConditionsAnActivationChangesNothing(t *testing.T) {
	stage := salespeople(t, trusttest.New(t), nil)
	stage.approve(proposal())
	refused := func(expected string, version int, mode string) {
		t.Helper()
		if _, refused := stage.activate(version, mode); refused.Code != expected {
			t.Errorf("%s of version %d: %q instead of %q", mode, version, refused.Code, expected)
		}
	}
	stage.Vault.Fail("halted.provider")
	refused("k03.halted.keys", 1, "active")
	stage.Vault.Fail("")
	refused("k03.invalid.not_found", 2, "active")
	refused("k03.conflict.state", 1, "rollback")
	if entries := stage.Chain.Entries("k03.policy-set"); len(entries) != 2 || stage.reads() {
		t.Errorf("%d entries, and the rules have changed", len(entries))
	}
	// A key set that could not be read is asked for again after two seconds.
	for end := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
		_, refused := stage.activate(1, "active")
		if refused.Code == "" {
			break
		}
		if refused.Code != "k03.halted.keys" || !time.Now().Before(end) {
			t.Fatal(refused.Code)
		}
	}
	refused("k03.conflict.state", 1, "active")
	refused("k03.conflict.state", 1, "shadow")
}
