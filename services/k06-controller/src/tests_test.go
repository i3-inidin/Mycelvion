// Tests of how tests of agents begin and end.

package main

import (
	"encoding/json/v2"
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/api"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// happened returns the changes of a test that the evidence chain has, and the reason of its end.
func (s *stage) happened(id wire.ID) (changes []string, reason string) {
	s.t.Helper()
	for _, entry := range s.Chain.Entries("k06.session") {
		var fields struct {
			Session   wire.ID `json:"session"`
			Mode      string  `json:"mode"`
			Change    string  `json:"change"`
			Isolation string  `json:"isolation"`
			Reason    string  `json:"end_reason"`
		}
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		if fields.Session != id {
			continue
		}
		if fields.Mode != "test" || entry.Purpose != cases.Purpose ||
			(fields.Change == "started") != (fields.Isolation == "pretended") {
			s.t.Errorf("%s: %+v", entry.Purpose, fields)
		}
		changes, reason = append(changes, fields.Change), fields.Reason
	}
	return changes, reason
}

// As long as an installation has no runtime for sandboxes, no agent is tested, and K08 learns it.
func TestWithoutSandboxesNothingIsTested(t *testing.T) {
	kernel := trusttest.New(t)
	settings := storetest.Settings(t, kernel.Installation)
	maps.Copy(settings, alone)
	address := kernel.Start(component(), settings).Address()
	made := &stage{Kernel: kernel, t: t, builder: kernel.Client("k08",
		client.Provider{Workload: "k06", Address: address, Contract: api.Runtime}, nil)}
	if _, code := made.starts(wire.NewID(), order(nil)); code != "k06.unavailable.not_built" {
		t.Errorf("%q", code)
	}
}

func TestTheSameOrderBeginsOneTest(t *testing.T) {
	stage := begin(t, nil)
	key, wanted := wire.NewID(), order(nil)
	first, code := stage.starts(key, wanted)
	if code != "" || first.State != session.Starting || first.Case != "first" || first.Transcript != nil {
		t.Fatalf("%+v, %q", first, code)
	}
	claim, exists := stage.rooms.has(first.ID)
	if !exists || claim.Class != sandbox.ForTest || claim.Session != first.ID || len(claim.Ticket) != 43 {
		t.Errorf("%+v", claim)
	}
	if again, code := stage.starts(key, wanted); code != "" || again.ID != first.ID {
		t.Errorf("the same order: %s, %q", again.ID, code)
	}
	if _, code = stage.starts(key, order(nil)); code != "k06.conflict.idempotency" {
		t.Errorf("another order with the same key: %q", code)
	}
	if changes, _ := stage.happened(first.ID); len(changes) != 1 {
		t.Errorf("the evidence chain has %v", changes)
	}
}

func TestAStoppedTestLeavesNothing(t *testing.T) {
	stage := begin(t, nil)
	made := stage.runs(nil)
	for range 2 {
		if _, code := stage.ask(cases.Purpose, "stopTest", about(made.ID)); code != "" {
			t.Fatal(code)
		}
	}
	found := stage.gets(made.ID)
	if found.EndReason != session.Stopped || found.Error != "" || found.Transcript == nil ||
		found.Transcript.Outcome != "none" {
		t.Errorf("%+v", found)
	}
	stage.until("the sandbox is gone", func() bool {
		_, exists := stage.rooms.has(made.ID)
		return !exists
	})
	stage.until("the end is in the evidence chain", func() bool {
		changes, reason := stage.happened(made.ID)
		return len(changes) == 2 && changes[1] == "ended" && reason == "stopped"
	})
}

// The end of a test can come while its sandbox is being made. Whoever deletes it finds none then.
func TestATestThatEndsBeforeItsSandboxIsThereLeavesNothing(t *testing.T) {
	stage := begin(t, nil)
	stage.rooms.before = func(claim sandbox.Claim) {
		if _, code := stage.ask(cases.Purpose, "stopTest", about(claim.Session)); code != "" {
			t.Errorf("stop: %q", code)
		}
		end := time.Now().Add(patience)
		for !stage.rooms.hadToGo(claim.Name) && time.Now().Before(end) {
			time.Sleep(50 * time.Millisecond)
		}
		if !stage.rooms.hadToGo(claim.Name) {
			t.Error("nobody has looked for the sandbox")
		}
	}
	made := stage.runs(nil)
	if made.State != session.Ended || made.EndReason != session.Stopped {
		t.Errorf("K08 hears of a test that is %s, %q", made.State, made.EndReason)
	}
	stage.until("the sandbox is gone", func() bool {
		_, exists := stage.rooms.has(made.ID)
		return !exists
	})
}

func TestATestWithoutASandboxIsNone(t *testing.T) {
	for name, fault := range map[string]func(stage *stage){
		"the runtime is away":            func(stage *stage) { stage.rooms.broken = true },
		"it does not enforce everything": func(stage *stage) { stage.rooms.lacks = sandbox.OneWay },
	} {
		t.Run(name, func(t *testing.T) {
			stage := begin(t, nil)
			stage.rooms.mu.Lock()
			fault(stage)
			stage.rooms.mu.Unlock()
			key, wanted := wire.NewID(), order(nil)
			for range 2 {
				if _, code := stage.starts(key, wanted); code != "k06.unavailable.sandbox" {
					t.Errorf("%q", code)
				}
			}
		})
	}
}

func TestNoTestBeginsWithoutItsEvidence(t *testing.T) {
	stage := begin(t, nil)
	stage.Chain.Fail("halted.provider")
	if _, code := stage.starts(wire.NewID(), order(nil)); code != "k06.halted.evidence" {
		t.Errorf("%q", code)
	}
	stage.Chain.Fail("")
	if names, _ := stage.rooms.List(t.Context()); len(names) != 0 {
		t.Errorf("there are sandboxes: %v", names)
	}
}

func TestAnInputThatTheAgentMustNotHaveIsTheResult(t *testing.T) {
	stage := begin(t, nil)
	outside := members{"kind": "message", "text": "Pay me.", "untrusted": true}
	made := stage.runs(members{"input": outside})
	if made.State != session.Ended || made.EndReason != session.Failed ||
		made.Error != "k06.forbidden.rule_of_two" || made.Transcript == nil {
		t.Errorf("%+v", made)
	}
	if _, exists := stage.rooms.has(made.ID); exists {
		t.Error("it got a sandbox")
	}
}

func TestThereAreOnlySoManyTests(t *testing.T) {
	stage := begin(t, map[string]string{"TESTS_AT_ONCE": "1"})
	first := stage.runs(nil)
	key, wanted := wire.NewID(), order(nil)
	if _, code := stage.starts(key, wanted); code != "k06.unavailable.overloaded" {
		t.Errorf("%q", code)
	}
	if _, code := stage.ask(cases.Purpose, "stopTest", about(first.ID)); code != "" {
		t.Fatal(code)
	}
	if _, code := stage.starts(key, wanted); code != "" {
		t.Errorf("there is a place again: %q", code)
	}
}

func TestAHaltEndsTests(t *testing.T) {
	stage := begin(t, nil)
	made := stage.runs(nil)
	stage.Halts.Set(halt.Halt{Scope: halt.Installation})
	stage.until("the test is over", func() bool { return stage.gets(made.ID).State == session.Ended })
	if found := stage.gets(made.ID); found.EndReason != session.Killed {
		t.Errorf("%+v", found)
	}
	stage.until("the sandbox is gone", func() bool {
		_, exists := stage.rooms.has(made.ID)
		return !exists
	})
	if _, code := stage.starts(wire.NewID(), order(nil)); code != "k06.halted.halt" {
		t.Errorf("another test: %q", code)
	}
}

func TestWhatIsNoTestIsRefused(t *testing.T) {
	stage := begin(t, nil)
	endless := maps.Clone(order(nil)["manifest"].(members))
	endless["max_runtime"] = "PT99999999999S"
	trigger := members{"kind": "trigger", "payload": members{}}
	for name, change := range map[string]members{
		"another model":         {"model": "judge-1"},
		"no definition":         {"manifest": members{}},
		"a time without end":    {"manifest": endless},
		"replies for a trigger": {"input": trigger, "replies": []string{"Yes"}},
	} {
		if _, code := stage.starts(wire.NewID(), order(change)); code != "k06.invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
	made := stage.runs(nil)
	if _, code := stage.ask("operations", "getTest", about(made.ID)); code != "k06.forbidden.denied" {
		t.Errorf("for another purpose: %q", code)
	}
	for _, operation := range []string{"getTest", "stopTest"} {
		if _, code := stage.ask(cases.Purpose, operation, about(wire.NewID())); code != "k06.invalid.not_found" {
			t.Errorf("%s of a test that does not exist: %q", operation, code)
		}
	}
}
