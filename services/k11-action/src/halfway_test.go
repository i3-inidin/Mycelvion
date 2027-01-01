// Executions that do not go through to the end: an instance that stops, an evidence chain that does not answer, a
// guardian that has sent nothing, and what people see of them.

package main

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
)

// gateway admits another version of the mail gateway, with some changes in its manifest, and returns its name.
func (s *stage) gateway(version string, changes map[string]any) string {
	s.t.Helper()
	tool := neighbourstest.MailGateway(neighbourstest.Area)
	tool.Version = version
	for name, value := range changes {
		tool.Manifest[name] = value
	}
	s.registry.Admit(tool)
	return tool.ID + "@" + version
}

// answered is what came back for a request.
type answered struct {
	carried

	refused string
}

// sendBeside sends the mail of a declaration while the test goes on, and returns as soon as the adapter has it.
func (s *stage) sendBeside(by *attempt, declared told) <-chan answered {
	s.t.Helper()
	before, answers := len(s.mail.Sent()), make(chan answered, 1)
	go func() {
		made, refused := s.execute(by, sending(declared, lunch))
		answers <- answered{made, refused}
	}()
	s.wait("the adapter has the mail", func() bool { return len(s.mail.Sent()) > before })
	return answers
}

// Nobody settles an execution twice. The instance that has sent the action seems to have stopped, so another one
// settles it: the token was used, so nobody knows. When the first one comes back after all, its late answer
// changes nothing any more.
func TestWhatAnInstanceLeavesBehindIsUnresolved(t *testing.T) {
	s := start(t)
	by := s.first()
	declared := s.allowed(by, by.mail(lunch))
	s.mail.Delay("performAction", 7*time.Second)
	answers := s.sendBeside(by, declared)
	id := s.executionOf(by, declared.ID)
	if under, refused := s.look("k06-proxy", by, id); refused != "" || under.State != "unresolved" ||
		under.Evidence != none || under.Receipt != nil {
		t.Errorf("on its way: %q, %+v", refused, under)
	}
	s.change("UPDATE execution SET until = now()")
	s.wait("the outcome", func() bool {
		left, _ := s.look("k06-proxy", by, id)
		return left.State == "unresolved" && left.Evidence != none
	})
	if late := <-answers; late.refused != "" || late.State != "unresolved" || late.ID != id {
		t.Errorf("the late answer is %+v", late)
	}
	if said := s.fields("t.step", "reason"); len(said) != 1 || said[0] != "internal" {
		t.Errorf("the attempt has ended with %q", said)
	}
	if said := s.fields("h.execution", "state"); len(said) != 1 || said[0] != "unresolved" {
		t.Errorf("the outcome is proven as %q", said)
	}
	if sent := s.mail.Sent(); len(sent) != 1 {
		t.Errorf("the adapter has got the action %d times", len(sent))
	}
}

// executionOf returns the execution of a declaration, as somebody finds it who has lost the answer.
func (s *stage) executionOf(by *attempt, declaration wire.ID) wire.ID {
	s.t.Helper()
	found, refused := s.about(by, "getDeclaration", declaration)
	if refused != "" || found.Execution == "" {
		s.t.Fatalf("%q, %+v", refused, found)
	}
	return found.Execution
}

func TestTheSameRequestWaitsForItsOutcome(t *testing.T) {
	s := start(t)
	by := s.first()
	request := sending(s.allowed(by, by.mail(lunch)), lunch)
	s.mail.Delay("performAction", 4*time.Second)
	first := make(chan string, 1)
	go func() {
		made, refused := s.execute(by, request)
		first <- made.State + refused
	}()
	s.wait("the adapter has the mail", func() bool { return len(s.mail.Sent()) == 1 })
	if _, refused := s.execute(by, request); refused != "conflict.execution_running" {
		t.Errorf("while it is sent: %q", refused)
	}
	if said := <-first; said != "done" {
		t.Errorf("the first request: %q", said)
	}
	if made, refused := s.execute(by, request); refused != "" || made.State != "done" || len(s.mail.Sent()) != 1 {
		t.Errorf("afterwards: %q, %+v", refused, made)
	}
}

// Without its proof nobody gets an outcome. But it is stored, so nothing is sent again.
func TestAnOutcomeWaitsForItsProof(t *testing.T) {
	s := start(t)
	by := s.first()
	declared := s.allowed(by, by.mail(lunch))
	request := sending(declared, lunch)
	s.Chain.Fail("halted.provider")
	for range 2 {
		if _, refused := s.execute(by, request); refused != "halted.evidence" {
			t.Errorf("without K13: %q", refused)
		}
	}
	if _, refused := s.look("k06-proxy", by, s.executionOf(by, declared.ID)); refused != "halted.evidence" {
		t.Errorf("found without K13: %q", refused)
	}
	s.agree()
	if made, refused := s.execute(by, request); refused != "" || made.State != "done" || made.Evidence == none {
		t.Errorf("with K13: %q, %+v", refused, made)
	}
	if sent := s.mail.Sent(); len(sent) != 1 {
		t.Errorf("the adapter has got the action %d times", len(sent))
	}
}

// behind lets a guardian stand before the mail gateway, before the unit starts. Only one tool can have one, so the
// other one has none.
func (s *stage) behind(guardian string) {
	s.t.Helper()
	text, err := os.ReadFile(configuration)
	if err != nil {
		s.t.Fatal(err)
	}
	var connected struct {
		Domains any              `json:"domains"`
		Tools   []map[string]any `json:"tools"`
		Targets any              `json:"targets"`
	}
	if err := json.Unmarshal(text, &connected); err != nil {
		s.t.Fatal(err)
	}
	for _, tool := range connected.Tools {
		delete(tool, "guardian")
		if tool["id"] == "mail-gateway" {
			tool["guardian"] = map[string]string{"name": guardian, "endpoint": "smtp://" + guardian + ":8465"}
		}
	}
	if text, err = json.Marshal(connected); err != nil {
		s.t.Fatal(err)
	}
	place := filepath.Join(s.t.TempDir(), "configuration.json")
	if err := os.WriteFile(place, text, 0o600); err != nil {
		s.t.Fatal(err)
	}
	s.settings["CONFIGURATION_FILE"] = place
}

func TestOnlyTheGuardianProvesABlock(t *testing.T) {
	s := prepare(t)
	s.behind("k20")
	guarded := s.gateway("1.6.0", map[string]any{"guardian": true})
	s.run()
	s.address = s.unit.Address()
	say := s.guardian("k20")
	anna := callctx.Token{Subject: neighbourstest.Anna}

	by := s.first()
	declared := s.allowed(by, with(by.mail(lunch), "tool", guarded))
	s.mail.Say(map[string]any{"state": "blocked", "status": "554"})
	answers := s.sendBeside(by, declared)
	if sent := s.mail.Sent()[0]; sent.Token != declared.Token || sent.Receipt == "" {
		t.Error("the guardian cannot check what it does not get")
	}
	say(s.last().Token, true)
	made := <-answers
	if made.refused != "" || made.State != "blocked" || made.BlockReason != "" || made.Evidence == none {
		t.Errorf("the agent gets %+v", made)
	}
	if found, refused := s.look("k01", s.permit(anna, by.run), made.ID); refused != "" ||
		found.State != "blocked" || found.BlockReason != "limit" {
		t.Errorf("the person gets %q, %+v", refused, found)
	}

	// The adapter says the same, but this guardian does not. It may have let the mail through before.
	by = s.first()
	made.carried, made.refused = s.execute(by,
		sending(s.allowed(by, with(by.mail(lunch), "tool", guarded)), lunch))
	if made.refused != "" || made.State != "unresolved" {
		t.Errorf("without the word of the guardian: %+v", made)
	}
	// It says so later after all.
	say(s.last().Token, true)
	s.wait("the block", func() bool {
		found, _ := s.look("k06-proxy", by, made.ID)
		return found.State == "blocked" && found.ResolvedBy == "guardian"
	})
}

func TestAPersonSeesWhatTheyHaveToFindOut(t *testing.T) {
	s := start(t)
	blind := s.gateway("1.7.0", map[string]any{"outcome": map[string]any{"guarantee": "unverifiable"}})
	by := s.first()
	s.mail.Say(map[string]any{"state": "unresolved"})
	made, refused := s.execute(by, sending(s.allowed(by, with(by.mail(lunch), "tool", blind)), lunch))
	if refused != "" || made.State != "unresolved" || made.Guarantee != "unverifiable" || made.Parameters != nil {
		t.Fatalf("the agent gets %q, %+v", refused, made)
	}
	anna := s.permit(callctx.Token{Subject: neighbourstest.Anna}, by.run)
	found, refused := s.look("k01", anna, made.ID)
	var mail struct {
		To []string `json:"to"`
	}
	if err := json.Unmarshal(found.Parameters, &mail); err != nil || refused != "" || len(mail.To) != 1 {
		t.Errorf("Anna sees %q, %+v, %v", refused, found, err)
	}
	ben := s.permit(callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp49"}, by.run)
	if _, refused := s.look("k01", ben, made.ID); refused != "invalid.not_found" {
		t.Errorf("somebody else: %q", refused)
	}
	if _, refused := s.look("k01", anna, wire.NewID()); refused != "invalid.not_found" {
		t.Errorf("one that nobody knows: %q", refused)
	}
}
