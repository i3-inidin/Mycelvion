// Tests of statements as evidence with the real programs: who finds one, and what becomes of it when a second
// person decides.

package main

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

// tell writes a statement of the employee and puts it into the index, as the other unit does.
func (s *shelf) tell(text string, sources ...wire.ID) retrieval.Statement {
	s.t.Helper()
	var made retrieval.Statement
	s.writer(employee).must(learning, "createStatement", saying(text, nil, sources...), &made)
	ctx := servicetest.Run(s.t)
	kept, err := s.records.Statements(ctx, []wire.ID{made.ID})
	if err != nil || len(kept) != 1 {
		s.t.Fatalf("kept is %+v, %v", kept, err)
	}
	in, err := s.records.Partition(ctx, area)
	if err != nil {
		s.t.Fatal(err)
	}
	statement := kept[made.ID]
	if err := s.index.Put(ctx, in, []knowledge.Entry{statement.Entry(text)}); err != nil {
		s.t.Fatal(err)
	}
	return made
}

func TestAPersonFindsTheStatementsThatTheyMayRead(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	made := stage.tell("Nobody pays for trips.", passage)
	for person, expected := range map[wire.Pseudonym][]wire.ID{
		employee: {passage, made.ID}, colleague: {made.ID}, administrator: nil,
	} {
		var found []wire.ID
		for _, each := range stage.ask(person, "trips").Evidence {
			found = append(found, each.Passage)
		}
		slices.Sort(found)
		slices.Sort(expected)
		if !slices.Equal(found, expected) {
			t.Errorf("%s finds %v, expected %v", person, found, expected)
		}
	}
	only := asking("trips", map[string]any{"statements_only": true})
	var found retrieval.Result
	stage.as(employee, area).must(question, "retrieve", only, &found)
	if len(found.Evidence) != 1 || found.Evidence[0].Text != "Nobody pays for trips." ||
		found.Evidence[0].Source != (retrieval.Origin{Standard: "statement", Trust: knowledge.TrustInternal}) ||
		found.Completeness != retrieval.Complete {
		t.Errorf("among the statements: %+v", found)
	}
	for scope, count := range map[string]int{"read:space/handbook": 1, "read:space/team": 0} {
		var found retrieval.Result
		stage.with(callctx.Token{Subject: employee, Area: area, Scope: scope}).must(question, "retrieve", only, &found)
		if len(found.Evidence) != count {
			t.Errorf("with %s: %+v", scope, found.Evidence)
		}
	}
	stage.as(administrator, area).refuses(question, "getPassage", cited(made.ID), "k09.invalid.not_found")
}

func TestTheDecisionOfASecondPersonShowsAtOnce(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	made := stage.tell("Nobody pays for trips.", passage)
	person, second := stage.as(employee, area), stage.writer(colleague)
	find := func(least knowledge.Status) []retrieval.Evidence {
		t.Helper()
		var found retrieval.Result
		request := asking("trips", map[string]any{"statements_only": true, "min_status": least})
		person.must(question, "retrieve", request, &found)
		return found.Evidence
	}
	if len(find(knowledge.Proposal)) != 1 || len(find(knowledge.Reviewed)) != 0 {
		t.Error("the least status does not count")
	}
	var reviewed retrieval.Statement
	second.must(learning, "reviewStatement", reviewing(made.ID, knowledge.Reviewed, "I have asked."), &reviewed)
	found := find(knowledge.Reviewed)
	if len(found) != 1 || found[0].Statement == nil || found[0].Statement.Status != knowledge.Reviewed ||
		found[0].Statement.Review == nil ||
		*found[0].Statement.Review != (retrieval.Reviewer{By: colleague, At: reviewed.Review.At}) {
		t.Fatalf("after the review: %+v", found)
	}
	// The index still has it after its end, until the other unit has taken it out.
	second.must(learning, "reviewStatement", reviewing(made.ID, knowledge.Rejected, "Not any more."), nil)
	if found := find(knowledge.Proposal); len(found) != 0 {
		t.Errorf("after the end: %+v", found)
	}
	var again retrieval.Evidence
	person.must(question, "getPassage", cited(made.ID), &again)
	if again.Text != "Nobody pays for trips." || again.Statement == nil ||
		again.Statement.Status != knowledge.Rejected {
		t.Errorf("cited again: %+v", again)
	}
	for _, status := range []knowledge.Status{knowledge.Rejected, knowledge.Invalid} {
		request := asking("trips", map[string]any{"min_status": status})
		person.refuses(question, "retrieve", request, "k09.invalid.request")
	}
}

func TestNobodyFindsAStatementOnErasedContent(t *testing.T) {
	stage := desk(t)
	object, passage := stage.put("Trips are free.", nil)
	made := stage.tell("Nobody pays for trips.", passage)
	stage.officer().must(audit, "erase", erasing(wire.NewID(), object), nil)
	if found := stage.ask(employee, "trips"); len(found.Evidence) != 0 {
		t.Errorf("found %+v", found.Evidence)
	}
	stage.as(employee, area).refuses(question, "getPassage", cited(made.ID), "k09.invalid.not_found")
}
