// What a guardian and people get of the rules, and when the unit is ready to say it.

package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// document is a rule document as somebody reads it who has only the contract.
type document struct {
	Content   jsontext.Value    `json:"content"`
	Version   int               `json:"version"`
	State     string            `json:"state"`
	Hash      wire.Hash         `json:"hash"`
	Signature jose.SignatureSet `json:"signature"`
	Evidence  wire.EvidenceRef  `json:"evidence"`
}

// about returns what a document says about itself.
func (d document) about(t *testing.T) (said struct {
	ID    string           `json:"id"`
	Area  string           `json:"area"`
	Tests []jsontext.Value `json:"tests"`
}) {
	t.Helper()
	if err := json.Unmarshal(d.Content, &said); err != nil {
		t.Fatal(err)
	}
	return said
}

// read calls an operation on rules, for a person through K01 or for K20 on its own account. The client checks
// the answer against the contract. Without one, read returns the reason.
func (s *stage) read(person *attempt, operation string, path map[string]string, into any) string {
	s.t.Helper()
	component, tokens, call := "k20", client.Tokens(nil), callctx.NewCall(rulebook.OwnAccount)
	if person != nil {
		component, tokens = "k01", person
		call.Purpose, call.Token = neighbourstest.Purpose, &person.claims
	}
	calls := s.Client(component, client.Provider{Workload: "k11", Address: s.address, Contract: api.Action}, tokens)
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	_, err := calls.Call(ctx, operation, client.Input{Path: path}, into)
	if err == nil {
		return ""
	}
	refused, answered := client.Received(err)
	if !answered {
		s.t.Fatal(err)
	}
	return reason(refused)
}

// checked returns the names of the documents that K20 gets, after the checks that it makes before it evaluates
// one (K20 LLD 2), and those of every other operation.
func (s *stage) checked() []string {
	s.t.Helper()
	var found []document
	if refused := s.read(nil, "listRuleDocuments", nil, &found); refused != "" {
		s.t.Fatal(refused)
	}
	service := keys.NewService(
		s.Client("k20", keys.Provider(s.Vault.Address), nil), servicetest.Catalogue(s.t, "k20"))
	published, err := service.KeySet(servicetest.Run(s.t), rulebook.SignedFor)
	if err != nil {
		s.t.Fatal(err)
	}
	names := make([]string, len(found))
	for index, each := range found {
		said := each.about(s.t)
		names[index] = fmt.Sprintf("%s@%d", said.ID, each.Version)
		content, err := wire.CanonicalJSON(each.Content)
		if err != nil {
			s.t.Fatal(err)
		}
		hash := wire.SHA256(content)
		statement := fmt.Appendf(nil, `{"area":%q,"hash":%q,"id":%q,"version":%d}`,
			said.Area, hash, said.ID, each.Version)
		if _, err := each.Signature.Verify(statement, jose.KeysOf(published, rulebook.SignedFor)); err != nil {
			s.t.Errorf("%s: %v", names[index], err)
		}
		if each.State != "active" || each.Hash != hash || len(said.Tests) > 0 || each.Evidence == (wire.EvidenceRef{}) {
			s.t.Errorf("%s is %s with %s, %d tests and the entry %v",
				names[index], each.State, each.Hash, len(said.Tests), each.Evidence)
		}
	}
	return names
}

// shipped returns the names of the rules of the product.
func shipped(t *testing.T) []string {
	t.Helper()
	rules, err := rulebook.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(rules))
	for index, each := range rules {
		names[index] = each.Name()
	}
	return names
}

func TestAGuardianGetsTheRulesInForce(t *testing.T) {
	s := start(t)
	if found := s.checked(); !slices.Equal(found, shipped(t)) {
		t.Errorf("%q instead of %q", found, shipped(t))
	}
}

func TestAPersonReadsTheRulesWithTheirTests(t *testing.T) {
	s := start(t)
	person := s.permit(callctx.Token{Subject: neighbourstest.Anna, Area: neighbourstest.Area}, wire.NewID())
	var listed []document
	if refused := s.read(person, "listRuleDocuments", nil, &listed); refused != "forbidden.denied" {
		t.Errorf("without a policy of K03: %q", refused)
	}
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == neighbourstest.Anna && asked.Action == "rule.read" &&
			asked.Resource.Type == "RuleSet" && asked.Resource.ID == string(neighbourstest.Area)
	})
	if refused := s.read(person, "listRuleDocuments", nil, &listed); refused != "" {
		t.Fatal(refused)
	}
	if len(listed) != len(shipped(t)) || len(listed[0].about(t).Tests) > 0 {
		t.Errorf("%d documents", len(listed))
	}
	at := map[string]string{"rule": "default.text.recipient-outside", "version": "1"}
	var one document
	if refused := s.read(person, "getRuleDocument", at, &one); refused != "" {
		t.Fatal(refused)
	}
	if said := one.about(t); said.ID != at["rule"] || len(said.Tests) < 2 {
		t.Errorf("%s with %d tests", said.ID, len(said.Tests))
	}
	at["version"] = "7"
	if refused := s.read(person, "getRuleDocument", at, nil); refused != "invalid.not_found" {
		t.Errorf("a version that there is not: %q", refused)
	}
}

// Without K18 or K13 no rule comes into force, and the unit is not ready to decide anything.
func TestTheUnitIsReadyWhenItsRulesAreInForce(t *testing.T) {
	s := prepare(t)
	s.Vault.Fail("halted.provider")
	s.run()
	if missing := s.unit.Log.Attribute(t, "waiting for another component", "waits_for"); missing != "rules in force" {
		t.Errorf("the unit waits for %q", missing)
	}
	s.Chain.Fail("halted.provider")
	s.Vault.Fail("")
	s.wait("the signatures", func() bool { return s.Vault.Used("sign "+rulebook.SignedFor) >= len(shipped(t)) })
	if report := s.unit.Report(); report.Ready || len(s.Chain.Entries("k11.rule-document")) > 0 {
		t.Errorf("ready without a proof: %v", report)
	}
	s.Chain.Fail("")
	s.address = s.unit.Address()
	if found := s.checked(); !slices.Equal(found, shipped(t)) {
		t.Errorf("%q instead of %q", found, shipped(t))
	}
	if entries := s.Chain.Entries("k11.rule-document"); len(entries) != len(shipped(t)) {
		t.Errorf("%d entries", len(entries))
	}
	// A program that starts again signs and proves nothing twice.
	if err := s.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	used := s.Vault.Used("sign " + rulebook.SignedFor)
	s.run()
	s.address = s.unit.Address()
	if len(s.checked()) != len(shipped(t)) || s.Vault.Used("sign "+rulebook.SignedFor) != used ||
		len(s.Chain.Entries("k11.rule-document")) != len(shipped(t)) {
		t.Error("the rules come into force a second time")
	}
}
