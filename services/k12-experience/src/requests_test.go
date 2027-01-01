// Tests of what K12 hands over and erases when a person asks for it (K12 LLD 3.6).

package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/retention"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/api"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

// office plays K17 on the stage. It remembers the runs that K12 knows of people.
type office struct {
	*privacytest.K17
	*stage

	// identity is the voice of K02, and directory what it knows about people.
	identity  *events.Bus
	directory *directory
	runs      map[wire.Pseudonym][]string
}

func opens(t *testing.T) *office {
	t.Helper()
	made := &office{runs: map[wire.Pseudonym][]string{}}
	made.stage = start(t, func(s *stage, settings map[string]string) {
		carrier := s.carry(settings)
		made.K17 = privacytest.Start(t, s.Installation, carrier, "k12")
		made.identity = s.joins(carrier, "k02", retention.Events)
		made.directory = startDirectory(t, s.Kernel)
		settings["FACTS_ADDRESS"] = made.directory.address
		maps.Copy(settings, made.Settings())
		settings["TELEMETRY_INTERVAL"] = "1s"
	})
	return made
}

// give lets K12 know something about a person: a run of their agent, what the person says about it, and
// an entry in their store.
func (o *office) give(t *testing.T, person wire.Pseudonym) {
	t.Helper()
	run, _, code := o.records(o.client("k05", person, helper), string(wire.NewID()), answered())
	if code == "" {
		said := map[string]any{"class": "wrong", "correction": "It says 12"}
		_, code = o.rates(o.client("k05", person), run, "one", said)
	}
	if code == "" {
		_, code = o.adds(o.client("k01", person), "one", always(words))
	}
	if code != "" {
		t.Fatal(code)
	}
	o.runs[person] = append(o.runs[person], string(run))
}

// has reports whether K12 still knows something of what it was given about a person.
func (o *office) has(t *testing.T, person wire.Pseudonym) bool {
	t.Helper()
	return o.text(`SELECT (EXISTS (SELECT FROM personal.store WHERE person = $1)
  OR EXISTS (SELECT FROM record WHERE run = ANY ($2::text[]::uuid[])))::text`, string(person), o.runs[person]) == "true"
}

func TestK12KeepsTheRulesOfHolders(t *testing.T) {
	o := opens(t)
	privacytest.Check(t, o.Installation, o.Collector, o.K17, privacytest.Component{
		Workload: "k12", Address: o.unit.Address(), Contract: api.Experience,
		Report: o.unit.Report, Give: o.give, Has: o.has,
	})
}

// A person gets their runs with their own words. Not even they get their store in this way: only their
// token opens it.
func TestAPersonGetsTheirRuns(t *testing.T) {
	o, person := opens(t), privacytest.Somebody()
	o.give(t, person)
	o.give(t, person)
	request := o.Open(t, privacy.Access, person)
	o.Confirmed(t, request, 1)
	calls := o.Client("k17", client.Provider{
		Workload: "k12", Address: o.unit.Address(), Contract: api.Experience,
	}, nil)
	ctx, cancel := callctx.With(t.Context(), callctx.NewCall(privacy.Purpose))
	defer cancel()
	var got runs.Export
	path := map[string]string{"request": string(request)}
	answer, err := calls.Call(ctx, "exportRuns", client.Input{Path: path}, &got)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Records) != 2 || got.Entries != 1 || got.Next != "" {
		t.Fatalf("handed over: %+v", got)
	}
	first := got.Records[0]
	if string(first.Run) != o.runs[person][0] || first.Agent != helper || first.Sender != "k05" ||
		first.Area != "sales" || first.Task != "answer" || len(first.Parts) != 2 {
		t.Errorf("the first run is %+v", first)
	}
	if said := first.Feedback; said == nil || said.Class != "wrong" || said.Correction != "It says 12" {
		t.Errorf("the feedback is %+v", first.Feedback)
	}
	if strings.Contains(string(answer.Body), words) {
		t.Error("K17 gets what only the person can open")
	}
}

func TestWhatAnErasureLeavesLeadsToNobody(t *testing.T) {
	o, person := opens(t), privacytest.Somebody()
	o.give(t, person)
	before := o.text("SELECT concat_ws(' ', id, run, objects[1], request, evidence) FROM record")
	request := o.Open(t, privacy.Erasure, person)
	if said := o.Confirmed(t, request, 1); said.Result != "done" || len(said.Evidence) != 1 {
		t.Errorf("confirmed: %+v", said)
	}
	after := o.everything()
	for _, each := range append(strings.Fields(before), string(helper)) {
		if strings.Contains(after, each) {
			t.Errorf("%s is still there", each)
		}
	}
	wanted := `2026-01-14 00:00:00 answer answered {graph} [` +
		`{"kind": "passage", "origin": "content_read", "source": "graph"}, ` +
		`{"code": "answered", "kind": "outcome", "origin": "agent_action"}] wrong`
	if left := o.text(`SELECT concat_ws(' ', recorded AT TIME ZONE 'UTC', task, ending, sources::text,
  parts::text, class) FROM record JOIN feedback ON feedback.record = record.id`); left != wanted {
		t.Errorf("left for the reports: %s", left)
	}
	left := o.text("SELECT concat(count(*), (SELECT count(*) FROM personal.entry)) FROM holder")
	if left != "00" {
		t.Errorf("pseudonyms behind hashes and entries of the store: %s", left)
	}
	proof := `{"cause":"erasure","personal_store":true,"records":1,"request":"` + string(request) + `"}`
	if fields := o.fields("l.deletion"); fields != proof {
		t.Errorf("proven: %s", fields)
	}
}

func TestAnErasureWaitsForItsProof(t *testing.T) {
	o, person := opens(t), privacytest.Somebody()
	o.give(t, person)
	o.Chain.Fail("halted.provider")
	request := o.Open(t, privacy.Erasure, person)
	privacytest.AwaitNotice(t, o.unit.Report, true)
	if !o.has(t, person) {
		t.Error("something is erased without its proof")
	}
	o.Chain.Fail("")
	if said := o.Confirmed(t, request, 1); said.Result != "done" || o.has(t, person) {
		t.Errorf("then confirmed: %+v", said)
	}
}

func TestAStepOfAnErasureIsProvenOnceAndRepeated(t *testing.T) {
	o, person := opens(t), privacytest.Somebody()
	o.give(t, person)
	mend := o.breaks("record")
	request := o.Open(t, privacy.Erasure, person)
	privacytest.AwaitNotice(t, o.unit.Report, true)
	if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 1 || !o.has(t, person) {
		t.Errorf("after the failure something is erased, or proven is %v", proofs)
	}
	mend()
	if said := o.Confirmed(t, request, 1); said.Result != "done" || len(said.Evidence) != 1 || o.has(t, person) {
		t.Errorf("then confirmed: %+v", said)
	}
	if proofs := o.Chain.Entries("l.deletion"); len(proofs) != 1 {
		t.Errorf("proven: %v", proofs)
	}
}
