// Tests of what a second person can make of a statement.

package knowledge_test

import (
	"slices"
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
	support := knowledge.Support{Passage: "p", Object: "o", Revision: 3}
	if support.Ref() != "o/p@3" {
		t.Errorf("the passage is called %s", support.Ref())
	}
}
