// Tests of what a second person can make of a statement, and of what follows from its sources.

package knowledge_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestWhatASecondPersonCanDecide(t *testing.T) {
	const reviewed, authoritative, rejected = knowledge.Reviewed, knowledge.Authoritative, knowledge.Rejected
	all := []knowledge.Status{
		knowledge.Proposal, knowledge.Proven, reviewed, authoritative, knowledge.Invalid, rejected,
	}
	for _, each := range []struct {
		status    knowledge.Status
		generated bool
		possible  []knowledge.Status
	}{
		{knowledge.Proposal, false, []knowledge.Status{reviewed, authoritative, rejected}},
		{knowledge.Proposal, true, []knowledge.Status{rejected}},
		{knowledge.Proven, true, []knowledge.Status{rejected}},
		{reviewed, false, []knowledge.Status{authoritative, rejected}},
		{authoritative, false, []knowledge.Status{rejected}},
		{knowledge.Invalid, false, nil},
		{rejected, false, nil},
	} {
		statement := knowledge.Statement{Status: each.status, Generated: each.generated}
		var possible []knowledge.Status
		for _, status := range all {
			if statement.CanBecome(status) {
				possible = append(possible, status)
			}
		}
		if !slices.Equal(possible, each.possible) {
			t.Errorf("%s, generated %v: %v, expected %v", each.status, each.generated, possible, each.possible)
		}
	}
}

func TestWhichStatementIsWorthMore(t *testing.T) {
	if !knowledge.Reviewed.Reaches(knowledge.Reviewed) || !knowledge.Proposal.Reaches(knowledge.Rejected) {
		t.Error("a statement in force is not worth as much as one that is not better")
	}
	if knowledge.Proposal.Reaches(knowledge.Proven) || knowledge.Invalid.Reaches(knowledge.Proposal) {
		t.Error("a statement is worth more than it should be")
	}
}

func TestAStatementIsAPassageOfItsOwn(t *testing.T) {
	statement := knowledge.Statement{ID: wire.NewID(), Space: "handbook", Language: "de"}
	expected := knowledge.Entry{Space: "handbook", Passage: knowledge.Passage{
		ID: statement.ID, Object: statement.ID, Revision: 1, End: 5, Text: "Züge.", Language: "de",
	}}
	if entry := statement.Entry("Züge."); entry != expected {
		t.Errorf("the entry is %+v", entry)
	}
}

func TestAStatementHasTheHighestClassOfItsSources(t *testing.T) {
	low, high := takenOver(), takenOver()
	low.ID, low.DataClassDefault, high.ID, high.DataClassDefault = "low", "public", "high", "confidential"
	sources := map[wire.ID]knowledge.Source{low.ID: low, high.ID: high}
	marks := map[wire.ID]knowledge.Mark{
		"a": {Source: "low"}, "b": {Source: "high"}, "d": {Source: "gone"},
		"c": {Source: "low", Label: "Nobody knows it"},
	}
	for objects, expected := range map[string]string{
		"a": "public", "ab": "confidential", "ba": "confidential", "ac": "", "da": "", "e": "", "": "",
	} {
		statement := knowledge.Statement{}
		for _, object := range objects {
			statement.Sources = append(statement.Sources, knowledge.Support{Object: wire.ID(object)})
		}
		class, known := statement.ClassOf(classes(t), marks, sources)
		if known != (expected != "") || known && class.ID != expected {
			t.Errorf("on %q: %s, %v", objects, class.ID, known)
		}
	}
}

func TestAStatementOfAModelIsAsTrustworthyAsItsSources(t *testing.T) {
	source, outside := takenOver(), true
	source.ID, source.Writers = "wiki", knowledge.Curated
	sources := map[wire.ID]knowledge.Source{source.ID: source}
	syncs := map[wire.ID]knowledge.Sync{source.ID: {OpenContainers: []string{"guests"}}}
	marks := map[wire.ID]knowledge.Mark{
		"a":       {Source: "wiki", Origin: knowledge.Origin{Container: "team"}},
		"b":       {Source: "wiki", Origin: knowledge.Origin{Container: "team", ExternalAuthor: &outside}},
		"c":       {Source: "wiki", Origin: knowledge.Origin{Container: "guests"}},
		"d":       {Source: "gone", Origin: knowledge.Origin{Container: "team"}},
		"deleted": {Source: "wiki"},
	}
	for objects, expected := range map[string]knowledge.Trust{
		"a": "internal", "a b": "external", "c a": "external", "a d": "external", "a deleted": "external",
		"a unknown": "external",
	} {
		statement := knowledge.Statement{Generated: true}
		for object := range strings.FieldsSeq(objects) {
			statement.Sources = append(statement.Sources, knowledge.Support{Object: wire.ID(object)})
		}
		if trust := statement.TrustOf(marks, sources, syncs); trust != expected {
			t.Errorf("of a model, on %q: %s", objects, trust)
		}
		statement.Generated = false
		if trust := statement.TrustOf(marks, sources, syncs); trust != knowledge.TrustInternal {
			t.Errorf("of a person, on %q: %s", objects, trust)
		}
	}
}

func TestWhatAStatementSaysAboutItself(t *testing.T) {
	old := wire.NewID()
	statement := knowledge.Statement{ID: wire.NewID(), Relations: []knowledge.Relation{
		{Kind: knowledge.Supports, Statement: wire.NewID()}, {Kind: knowledge.Replaces, Statement: old},
	}}
	if statement.Replaced() != old || statement.Origin() != "human" || !statement.Erased() {
		t.Errorf("replaces %s, origin %s, erased %v", statement.Replaced(), statement.Origin(), statement.Erased())
	}
	statement.Generated, statement.Relations = true, statement.Relations[:1]
	if statement.Replaced() != "" || statement.Origin() != "generated" {
		t.Errorf("replaces %s, origin %s", statement.Replaced(), statement.Origin())
	}
	if statement.TextPlace() == statement.ReasonPlace() {
		t.Error("text and justification are sealed for the same place")
	}
	itself := knowledge.Support{Passage: statement.ID, Object: statement.ID, Revision: 1}
	if statement.Itself() != itself {
		t.Errorf("it is cited as %+v", statement.Itself())
	}
	support := knowledge.Support{Passage: "p", Object: "o", Revision: 3}
	if support.Ref() != "o/p@3" {
		t.Errorf("the passage is called %s", support.Ref())
	}
}
