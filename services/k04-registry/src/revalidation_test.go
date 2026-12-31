// Tests of agents that an incident blocks until K08 has tested them again (K04 LLD 3.2).

package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/incidents"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/testruns"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// asksForTests is what K21 publishes when an incident asks for new tests of an agent.
func asksForTests(incident, of wire.ID) members {
	return members{
		"incident": incident, "kind": "guardian_block", "severity": "high",
		"evidence":    wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)},
		"consequence": "revalidate", "state": "requested", "entry": of,
	}
}

// result is what K08 publishes about the version 1.0.0 of an agent.
func result(incident, of, run wire.ID) members {
	return members{
		"revalidation": wire.NewID(), "entry": of, "version": "1.0.0", "incident": incident, "test_run": run,
	}
}

// admittedAgent returns an agent whose version 1.0.0 is admitted.
func (s *stage) admittedAgent() (registry.Entry, registry.Admission) {
	s.t.Helper()
	agent := s.register(entry(registry.Agent, nil))
	s.agentVersion(agent, "1.0.0", ofAgent(nil))
	return agent, s.admitted(agent, "1.0.0")
}

// becomes waits until the check says that an agent is in a state.
func (s *stage) becomes(agent registry.Entry, state registry.AdmissionState) {
	s.t.Helper()
	s.wait("the agent is "+string(state), func() bool {
		return s.check("k02", parts{"kind": "agent", "subject": string(agent.ID)}).State == state
	})
}

// confirming returns the request with which somebody confirms a run of K08.
func confirming(by wire.Pseudonym, id, run wire.ID) request {
	return changing(by, id, registry.Admitted, members{"revalidation_run": run})
}

func TestAnIncidentBlocksAnAgentUntilItHasPassed(t *testing.T) {
	stage, listener := startWithEvents(t)
	agent, made := stage.admittedAgent()
	reports, tests := stage.speaker("k21", incidents.Contract), stage.speaker("k08", testruns.Events)
	incident, run := wire.NewID(), wire.NewID()
	try := func(when string, wanted request, want string) {
		t.Helper()
		if code := stage.do(wanted, nil); code != want {
			t.Errorf("%s: %q", when, code)
		}
	}

	reports("k21.incident.consequence", asksForTests(incident, agent.ID))
	stage.becomes(agent, registry.Revalidation)
	try("before K08 has said anything", confirming(deputy, made.ID, run), "conflict.revalidation_open")
	tests("k08.revalidation.failed", result(incident, agent.ID, wire.NewID()))
	stage.wait("the failed tests", func() bool { return stage.admission(made.ID).Revalidation != nil })
	try("after failed tests", confirming(deputy, made.ID, run), "conflict.revalidation_open")
	tests("k08.revalidation.passed", result(incident, agent.ID, run))
	stage.wait("the passed tests", func() bool { return stage.admission(made.ID).Revalidation.Run == run })
	try("another run", confirming(deputy, made.ID, wire.NewID()), "conflict.revalidation_open")
	try("the owner", confirming(owner, made.ID, run), "forbidden.denied")
	try("a reviewer", confirming(reviewer, made.ID, run), "forbidden.denied")
	try("a colleague", confirming(colleague, made.ID, run), "invalid.not_found")
	stage.becomes(agent, registry.Revalidation)
	var restored registry.Admission
	stage.must(confirming(deputy, made.ID, run), &restored)
	if restored.State != registry.Admitted || restored.Reviewer != deputy || restored.Incident != incident ||
		restored.Revalidation != nil {
		t.Errorf("restored: %+v", restored)
	}

	// The same incident does nothing a second time; another one does.
	reports("k21.incident.consequence", asksForTests(incident, agent.ID))
	reports("k21.incident.consequence", asksForTests(wire.NewID(), agent.ID))
	stage.becomes(agent, registry.Revalidation)
	var changes []string
	for _, proof := range stage.Chain.Entries("k04.admission") {
		changes = append(changes, proofValue(t, proof, "change"))
		if last := len(changes); last == 3 && (proof.Principal != "" || proof.Purpose != "system.admissions" ||
			proofValue(t, proof, "incident") != string(incident)) {
			t.Errorf("proof of the block %+v", proof)
		}
	}
	if fmt.Sprint(changes) != "[proposed admitted revalidation restored revalidation]" {
		t.Errorf("proofs %v", changes)
	}
	stage.wait("the events", func() bool { return len(listener.data(t, "k04.admission.changed")) == 5 })
	for _, told := range listener.data(t, "k04.admission.changed")[2:4] {
		if told["incident"] != string(incident) {
			t.Errorf("K21 cannot tell why: %v", told)
		}
	}
}

// K08 has no tests for such an agent. K21 sees in the check why there is no block (K21 LLD 2.2).
func TestAnAgentOutsideThePlatformIsNotBlocked(t *testing.T) {
	stage, _ := startWithEvents(t)
	desk := stage.register(entry(registry.Agent, nil))
	version := versionOf("1.0.0", ofClient(), members{"origin": "external"})
	if code := stage.addVersion(owner, desk.ID, version); code != "" {
		t.Fatalf("version: %s", code)
	}
	made := stage.admitted(desk, "1.0.0")
	stage.speaker("k21", incidents.Contract)("k21.incident.consequence", asksForTests(wire.NewID(), desk.ID))
	stage.wait("the refusal in the log", func() bool {
		return slices.ContainsFunc(stage.unit.Log.Messages(), func(message string) bool {
			return strings.Contains(message, "an incident changes nothing here")
		})
	})
	found := stage.check("k21", parts{"kind": "agent", "subject": string(desk.ID)})
	if !found.Admitted || found.Admission != made.ID || found.Origin != registry.External {
		t.Errorf("K21 learns %+v", found)
	}
}

// The block waits until it can be proven, and the health report says that it waits.
func TestABlockWaitsForItsProof(t *testing.T) {
	stage, _ := startWithEvents(t)
	agent, _ := stage.admittedAgent()
	reports := stage.speaker("k21", incidents.Contract)
	stage.Chain.Fail("halted.provider")
	reports("k21.incident.consequence", asksForTests(wire.NewID(), agent.ID))
	stage.wait("the notice", func() bool {
		return slices.ContainsFunc(stage.unit.Report().Notices, func(notice string) bool {
			return strings.Contains(notice, incidents.Subject)
		})
	})
	stage.Chain.Fail("")
	stage.becomes(agent, registry.Revalidation)
}

func TestNothingGetsAroundTheTestsAfterAnIncident(t *testing.T) {
	stage := start(t, nil)
	agent, made := stage.admittedAgent()
	large := stage.admitted(stage.modelWith(nil, "1.0.0"), "1.0.0")
	try := func(what string, wanted request, want string) {
		t.Helper()
		if code := stage.do(wanted, nil); code != want {
			t.Errorf("%s: %q", what, code)
		}
	}
	because := members{"incident": wire.NewID()}
	try("tests of a model", changing(owner, large.ID, registry.Revalidation, because), "invalid.request")
	try("tests without an incident", changing(owner, made.ID, registry.Revalidation, nil), "invalid.request")
	try("by an auditor", changing(auditor, made.ID, registry.Revalidation, because), "forbidden.denied")
	var renewal registry.Admission
	stage.must(asking(owner, agent, "1.0.0", nil), &renewal)
	try("by the owner", changing(owner, made.ID, registry.Revalidation, because), "")
	try("the same incident", changing(owner, made.ID, registry.Revalidation, because), "conflict.state")

	try("a suspension", changing(owner, made.ID, registry.Suspended, nil), "conflict.state")
	try("a second person", changing(reviewer, made.ID, registry.Admitted, nil), "forbidden.denied")
	try("a renewal", deciding(reviewer, renewal.ID, nil), "conflict.revalidation_open")
	clearer := ofAgent(members{"instructions": "Answer from the sources only, and name them."})
	if patched := stage.agentVersion(agent, "1.0.1", clearer); patched.InheritedIn != nil {
		t.Errorf("a patch version runs in %v", patched.InheritedIn)
	}
	stage.becomes(agent, registry.Revalidation)

	stage.agentVersion(agent, "2.0.0", ofAgent(nil))
	stage.admitted(agent, "2.0.0")
	stage.becomes(agent, registry.Admitted)
	if found := stage.admission(made.ID); found.State != registry.Superseded {
		t.Errorf("the blocked one is %s", found.State)
	}
}
