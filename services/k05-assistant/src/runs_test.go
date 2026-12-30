// Tests of what K12 gets to know about the run of an answer (K05 LLD 4).

package main

import (
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// record waits for a record of K12. The first one has the number 0.
func (s *stage) record(number int) standin.Record {
	s.t.Helper()
	s.wait("the record of a run", func() bool { return len(s.memory.Records()) > number })
	return s.memory.Records()[number]
}

// ended is the part that says how a run has ended.
func ended(code string) standin.Part {
	return standin.Part{Origin: "agent_action", Kind: "outcome", Code: code}
}

func TestK12GetsARecordOfEveryRun(t *testing.T) {
	stage := start(t)
	document, wish := standin.Original("Take the train."), standin.Preference("Be brief.")
	stage.knowledge.Release(document)
	stage.memory.Remember(anna, wish)
	answer, _ := stage.ask("", question)
	want := standin.Record{
		Subject: anna, Purpose: "learn", Key: string(answer.ID), Run: stage.Chain.Entries("f.answer")[0].Run,
		Task: "answer", Used: []wire.ID{wish.ID},
		Parts: []standin.Part{ended("answered"), {
			Origin: "content_read", Kind: "passage", Ref: string(document.ID), Object: document.Anchor.Object,
			Source: "graph", Evidence: document.Evidence,
		}},
	}
	if got := stage.record(0); !reflect.DeepEqual(got, want) {
		t.Errorf("K12 gets %+v, not %+v", got, want)
	}
	stage.knowledge.Find(func(standin.Search) standin.Hits { return standin.Hits{} })
	stage.ask("", question)
	if got := stage.record(1).Parts; !reflect.DeepEqual(got, []standin.Part{ended("abstained.no_evidence")}) {
		t.Errorf("without evidence K12 gets %+v", got)
	}
	stage.knowledge.Fail("halted.provider")
	stage.ask("", question)
	missing := standin.Part{Origin: "agent_action", Kind: "error", Code: "k09.halted.provider"}
	if got := stage.record(2).Parts; !reflect.DeepEqual(got, []standin.Part{ended("unavailable"), missing}) {
		t.Errorf("without K09 it gets %+v", got)
	}
}

// Nobody waits for K12, and no run is lost because it was away.
func TestARecordWaitsForK12(t *testing.T) {
	stage := start(t)
	stage.memory.Fail("halted.provider")
	answer, _ := stage.ask("", question)
	stage.wait("a notice", func() bool { return stage.notice("run records") != nil })
	stage.memory.Fail("")
	if got := stage.record(0); got.Key != string(answer.ID) {
		t.Errorf("K12 gets %+v", got)
	}
	stage.wait("the end of the notice", func() bool { return stage.notice("run records") == nil })
	if status, code := stage.rate(anna, answer.ID, "helpful", ""); status != http.StatusAccepted {
		t.Errorf("the rating gets %d %s", status, code)
	}
	if all := stage.memory.Records(); len(all) != 1 {
		t.Errorf("K12 gets %+v", all)
	}
}

// What K12 refuses does not hold up the next record, and nobody can rate an answer that it does not know.
func TestARecordThatK12Refuses(t *testing.T) {
	stage := start(t)
	stage.memory.Fail("forbidden.origin")
	answer, _ := stage.ask("", question)
	stage.wait("a line in the log", func() bool {
		return slices.Contains(stage.unit.Log.Messages(),
			"K12 has no record of a run, so it takes no feedback about the answer")
	})
	stage.memory.Fail("")
	if _, code := stage.rate(anna, answer.ID, "helpful", ""); code != "unavailable.provider" {
		t.Errorf("the rating gets %q", code)
	}
	next, _ := stage.ask("", question)
	if got := stage.record(0); got.Key != string(next.ID) {
		t.Errorf("K12 gets %+v", got)
	}
}
