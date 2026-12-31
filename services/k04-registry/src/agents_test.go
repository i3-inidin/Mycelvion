// Tests of agents of the platform: nobody admits one that K08 has not tested exactly as it is (K04 LLD
// 2.2 and 3, step 2).

package main

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/testruns"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// builder is a stand-in for K08 with the test runs that a test invents.
type builder struct {
	t         *testing.T
	catalogue *problem.Catalogue

	mu      sync.Mutex
	runs    map[string]members
	askedBy []wire.Pseudonym
	failure string
}

// newBuilder serves test runs and returns their address.
func newBuilder(t *testing.T, kernel *trusttest.Kernel) (*builder, string) {
	t.Helper()
	made := &builder{t: t, catalogue: servicetest.Catalogue(t, "k08"), runs: map[string]members{}}
	return made, kernel.Serve("k08", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k08"),
		Provided: []server.Provided{{
			Contract: testruns.Contract, Handlers: server.Handlers{"getTestRun": made.run},
		}},
	})
}

// run answers the operation getTestRun.
func (b *builder) run(_ context.Context, request *server.Request) (*server.Answer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failure != "" {
		return nil, b.catalogue.New(b.failure)
	}
	b.askedBy = append(b.askedBy, request.Call.Token.Subject)
	run, known := b.runs[request.Path["testrun"]]
	if !known {
		return nil, b.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, run), nil
}

// tested adds a run of the tests of a manifest and returns its ID.
func (b *builder) tested(manifest members, state string) wire.ID {
	b.t.Helper()
	encoded, err := json.Marshal(manifest)
	if err != nil {
		b.t.Fatal(err)
	}
	text, err := wire.CanonicalJSON(encoded)
	if err != nil {
		b.t.Fatal(err)
	}
	id := wire.NewID()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runs[string(id)] = testRun(id, state, wire.SHA256(text))
	return id
}

// testRun returns a run as K08 answers it.
func testRun(id wire.ID, state string, manifest wire.Hash) members {
	hash := wire.SHA256([]byte("anything"))
	made := members{
		"id": id, "entry": wire.NewID(), "subject": hash, "reason": "publish", "state": state,
		"manifest_hash": manifest, "suite_hash": hash, "progress": members{"done": 3, "of": 3}, "started": wire.Now(),
	}
	if state == "running" {
		return made
	}
	made["report"] = members{
		"manifest_hash": manifest, "suite_hash": hash, "failed_before": 0, "cases": []members{},
		"should_score": 1, "should_threshold": 0.8, "models": []string{"large-3"},
		"coverage": members{"tools": 1, "action_types": 1, "injection_sources": 1}, "warnings": []members{},
		"cost_cents": 2,
	}
	if state != "review" {
		made["ended"], made["report_hash"] = wire.Now(), hash
		made["evidence"] = wire.EvidenceRef{Sequence: 7, Hash: hash}
	}
	return made
}

// fail lets every question fail with a reason. An empty one ends that.
func (b *builder) fail(reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failure = reason
}

// agentVersion registers a version of an agent whose tests have passed, and returns the answer.
func (s *stage) agentVersion(of registry.Entry, number string, manifest members) registry.Version {
	s.t.Helper()
	run := s.builder.tested(manifest, "passed")
	var made registry.Version
	s.must(request{by: owner, operation: "registerVersion", entry: of.ID, body: versionOf(
		number, manifest, members{"test_run": run},
	)}, &made)
	return made
}

func TestATestedAgentIsAdmitted(t *testing.T) {
	stage := start(t, nil)
	agent := stage.register(entry(registry.Agent, nil))
	version := stage.agentVersion(agent, "1.0.0", ofAgent(nil))
	made := stage.admitted(agent, "1.0.0")
	if made.State != registry.Admitted || made.Hash != version.Hash {
		t.Errorf("admission %+v", made)
	}
	found := stage.check("k02", parts{"kind": "agent", "subject": string(agent.ID)})
	if !found.Admitted || found.Limits.Autonomy != "assist" || found.Limits.Contacts == nil ||
		len(found.Limits.Contacts) != 0 || !slices.Equal(found.Limits.Models, []string{"large-3"}) {
		t.Errorf("the check says %+v with the limits %+v", found, found.Limits)
	}
	if !slices.Equal(stage.builder.askedBy, []wire.Pseudonym{deputy}) {
		t.Errorf("K08 was asked by %v", stage.builder.askedBy)
	}
}

func TestAnAgentWithoutPassedTestsIsNotEvenProposed(t *testing.T) {
	stage := start(t, nil)
	agent := stage.register(entry(registry.Agent, nil))
	runs := map[string]wire.ID{
		"1.0.0": "", "1.1.0": wire.NewID(), "1.2.0": stage.builder.tested(ofAgent(nil), "running"),
		"1.3.0": stage.builder.tested(ofAgent(nil), "review"), "1.4.0": stage.builder.tested(ofAgent(nil), "failed"),
		"1.5.0": stage.builder.tested(ofAgent(members{"autonomy": "supervised"}), "passed"),
	}
	for number, run := range runs {
		wanted := versionOf(number, ofAgent(nil), nil)
		if run != "" {
			wanted["test_run"] = run
		}
		if code := stage.addVersion(owner, agent.ID, wanted); code != "" {
			t.Fatalf("version %s: %s", number, code)
		}
		if code := stage.do(asking(owner, agent, number, nil), nil); code != "conflict.not_passed" {
			t.Errorf("version %s: %q", number, code)
		}
	}
	stage.agentVersion(agent, "2.0.0", ofAgent(nil))
	for _, failure := range []string{"halted.provider", "unavailable.not_built", "forbidden.denied"} {
		stage.builder.fail(failure)
		if code := stage.do(asking(owner, agent, "2.0.0", nil), nil); code != failure {
			t.Errorf("K08 answers %s: %q", failure, code)
		}
	}
	var found []registry.Admission
	stage.must(request{by: auditor, operation: "listAdmissions"}, &found)
	if len(found) != 0 {
		t.Errorf("admissions %+v", found)
	}
}

func TestAPatchVersionOfAnAgentNeedsTestsOfItsOwn(t *testing.T) {
	stage := start(t, nil)
	agent := stage.register(entry(registry.Agent, nil))
	stage.agentVersion(agent, "1.0.0", ofAgent(nil))
	first := stage.admitted(agent, "1.0.0")

	clearer := ofAgent(members{"instructions": "Answer from the sources only, and name them."})
	wanted := versionOf("1.0.1", clearer, members{"test_run": stage.builder.tested(clearer, "passed")})
	proofs := len(stage.Chain.Entries("k04.entry"))
	stage.builder.fail("halted.provider")
	if code := stage.addVersion(owner, agent.ID, wanted); code != "halted.provider" {
		t.Errorf("nobody knows whether the tests have passed: %q", code)
	}
	if more := len(stage.Chain.Entries("k04.entry")) - proofs; more != 0 {
		t.Errorf("%d proofs of a version that is not registered", more)
	}
	stage.builder.fail("")
	var second registry.Version
	stage.must(request{by: owner, operation: "registerVersion", entry: agent.ID, body: wanted}, &second)
	if !slices.Equal(second.InheritedIn, []wire.Area{"works"}) {
		t.Errorf("inherited in %v", second.InheritedIn)
	}
	if found := stage.admission(first.ID); found.State != registry.Superseded {
		t.Errorf("the first one is %s", found.State)
	}

	var untested registry.Version
	stage.must(request{by: owner, operation: "registerVersion", entry: agent.ID, body: versionOf(
		"1.0.2", clearer, nil,
	)}, &untested)
	found := stage.check("k03", parts{"kind": "agent", "subject": string(agent.ID)})
	if untested.InheritedIn != nil || !found.Admitted || found.Number.String() != "1.0.1" {
		t.Errorf("inherited in %v, admitted is %+v", untested.InheritedIn, found)
	}
}

func TestPeopleRelatedAgentsAreNotAdmittedYet(t *testing.T) {
	stage := start(t, nil)
	agent := stage.register(entry(registry.Agent, members{"risk_class": "high"}))
	stage.agentVersion(agent, "1.0.0", ofAgent(members{
		"people_related": true, "about_people": []string{"availability"},
	}))
	if code := stage.do(asking(owner, agent, "1.0.0", nil), nil); code != "unavailable.not_built" {
		t.Errorf("without the review of K17: %q", code)
	}
}
