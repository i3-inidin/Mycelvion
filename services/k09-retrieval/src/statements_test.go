// Tests of statements over the contract (K09 LLD 2.2): who writes and reviews them, what takes their place,
// and how they end with their sources.

package main

import (
	"bytes"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

func TestAStatementIsWrittenOnceWithProofAndEvent(t *testing.T) {
	stage := desk(t)
	object, passage := stage.put("Trips are free.", nil)
	until := wire.At(time.Now().Add(time.Hour))
	request := saying("Nobody pays for a trip.", map[string]any{"language": "en", "valid_until": until}, passage)
	var made, again retrieval.Statement
	person := stage.writer(employee)
	person.must(learning, "createStatement", request, &made)
	person.must(learning, "createStatement", request, &again)
	if !reflect.DeepEqual(made, again) {
		t.Errorf("the repeat answers %+v instead of %+v", again, made)
	}
	expected := retrieval.Statement{
		ID: made.ID, Area: area, Space: "handbook", Status: knowledge.Proposal, Origin: "human",
		Text: "Nobody pays for a trip.", Language: "en", Sources: []wire.ID{passage}, ValidUntil: until,
		Owners: []wire.Pseudonym{employee}, Relations: []knowledge.Relation{}, DataClass: "internal",
		Created: made.Created, Evidence: made.Evidence,
	}
	if !reflect.DeepEqual(made, expected) {
		t.Errorf("made is %+v, expected %+v", made, expected)
	}
	entry := stage.Chain.Only(t, "k09.statement")
	source := knowledge.Support{Passage: passage, Object: object, Revision: 1}
	fields := statementEntry{
		made.ID, "created", knowledge.Proposal, "human", wire.SHA256([]byte(made.Text)), []string{source.Ref()},
	}
	if proven := decode[statementEntry](t, entry.Fields); !reflect.DeepEqual(proven, fields) ||
		entry.Principal != employee {
		t.Errorf("entry %+v, %+v", entry, proven)
	}
	stage.hears(made.ID, knowledge.Proposal, employee, "")
	kept, err := stage.records.Statements(t.Context(), []wire.ID{made.ID})
	if err != nil || len(kept) != 1 || bytes.Contains(kept[made.ID].Text.Data, []byte("Nobody")) {
		t.Errorf("kept is %+v, %v", kept, err)
	}
}

func TestWhatNobodyCanWrite(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	_, hidden := stage.put("Trips are long.", func(_ *knowledge.Object, rights *knowledge.Rights) {
		rights.Persons = []wire.Pseudonym{administrator}
	})
	_, secret := stage.put("Trips cost 5.", func(item *knowledge.Object, _ *knowledge.Rights) {
		item.Label = "Confidential"
	})
	person := stage.writer(employee)
	var other retrieval.Statement
	person.must(learning, "createStatement", saying("Elsewhere.", map[string]any{"space": "team"}, passage), &other)
	const denied, unseen, wrong = "k09.forbidden.denied", "k09.invalid.not_found", "k09.invalid.request"
	limited := func(scope string) *caller {
		return stage.with(callctx.Token{Subject: employee, Area: area, Scope: scope})
	}
	now := time.Now()
	twice := []knowledge.Relation{
		{Kind: knowledge.Replaces, Statement: wire.NewID()}, {Kind: knowledge.Replaces, Statement: wire.NewID()},
	}
	for name, each := range map[string]struct {
		by      *caller
		request client.Input
		code    string
	}{
		"by nobody who may":    {stage.writer(administrator), saying("Mine.", nil, passage), denied},
		"in an unknown space":  {person, saying("Mine.", map[string]any{"space": "nowhere"}, passage), denied},
		"with a reading token": {stage.as(employee, area), saying("Mine.", nil, passage), denied},
		"with a token for another space": {
			limited("read:knowledge write:space/team"), saying("Mine.", nil, passage), denied,
		},
		"on an unknown passage": {person, saying("Mine.", nil, passage, wire.NewID()), unseen},
		"on a hidden passage":   {person, saying("Mine.", nil, passage, hidden), unseen},
		"about an unknown one":  {person, saying("Mine.", replacingIt(wire.NewID()), passage), unseen},
		"above its space":       {person, saying("Mine.", nil, passage, secret), "k09.invalid.data_class"},
		"for another space":     {person, saying("Mine.", replacingIt(other.ID), passage), wrong},
		"for two others":        {person, saying("Mine.", map[string]any{"relations": twice}, passage), wrong},
		"owned by an agent": {
			person, saying("Mine.", map[string]any{"owners": []string{"a-01h2xcejqtf2nbrexx3vqjhp41"}}, passage), wrong,
		},
		"valid for no time": {person, saying("Mine.", map[string]any{
			"valid_from": wire.At(now), "valid_until": wire.At(now),
		}, passage), wrong},
	} {
		if refused := each.by.call(learning, "createStatement", each.request, nil); refused == nil ||
			refused.Code != each.code {
			t.Errorf("%s: %+v, expected %s", name, refused, each.code)
		}
	}
	if all := stage.changes(); len(all) != 1 {
		t.Errorf("proven are %v", all)
	}
}

func TestASecondPersonDecides(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	var made, reviewed, again retrieval.Statement
	stage.writer(employee).must(learning, "createStatement", saying("Nobody pays.", nil, passage), &made)
	yes := reviewing(made.ID, knowledge.Reviewed, "I have asked.")
	const last = "k09.conflict.statement_state"
	stage.writer(employee).refuses(learning, "reviewStatement", yes, "k09.conflict.second_person")
	stage.writer(administrator).refuses(learning, "reviewStatement", yes, "k09.invalid.not_found")
	stage.as(colleague, area).refuses(learning, "reviewStatement", yes, "k09.forbidden.denied")

	second := stage.writer(colleague)
	second.must(learning, "reviewStatement", yes, &reviewed)
	if review := reviewed.Review; reviewed.Status != knowledge.Reviewed || reviewed.Text != "Nobody pays." ||
		review == nil || review.By != colleague || review.Justification != "I have asked." {
		t.Errorf("reviewed is %+v", reviewed)
	}
	second.must(learning, "reviewStatement", yes, &again)
	if !reflect.DeepEqual(reviewed, again) {
		t.Errorf("the repeat answers %+v instead of %+v", again, reviewed)
	}
	second.refuses(learning, "reviewStatement", reviewing(made.ID, knowledge.Reviewed, "Once more."), last)
	second.must(learning, "reviewStatement", reviewing(made.ID, knowledge.Authoritative, "So it is."), nil)
	second.refuses(learning, "reviewStatement", yes, last)
	second.must(learning, "reviewStatement", reviewing(made.ID, knowledge.Rejected, "Not any more."), nil)
	second.refuses(learning, "reviewStatement", reviewing(made.ID, knowledge.Authoritative, "But yes."), last)
	expected := []string{"created proposal", "reviewed reviewed", "reviewed authoritative", "rejected rejected"}
	if all := stage.changes(); !slices.Equal(all, expected) {
		t.Errorf("proven are %v", all)
	}
	// Whoever gets the text of a statement has an entry about it.
	if given := stage.Chain.Entries("f.retrieval.evidence"); len(given) != 4 {
		t.Errorf("%d times the text was given out", len(given))
	}
}

func TestAStatementTakesThePlaceOfAnother(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", shared)
	one, other := stage.writer(employee), stage.writer(colleague)
	var first, second, third retrieval.Statement
	one.must(learning, "createStatement", saying("Nobody pays.", nil, passage), &first)
	stage.hears(first.ID, knowledge.Proposal, employee, "")
	other.must(learning, "createStatement", saying("No one pays.", replacingIt(first.ID), passage), &second)
	stage.hears(second.ID, knowledge.Proposal, colleague, first.ID)
	stage.hears(first.ID, knowledge.Invalid, employee, "")

	one.must(learning, "reviewStatement", reviewing(second.ID, knowledge.Reviewed, "Right."), nil)
	stage.hears(second.ID, knowledge.Reviewed, colleague, "")
	// What was reviewed stays until somebody has reviewed the new one as well.
	other.must(learning, "createStatement", saying("Some pay.", replacingIt(second.ID), passage), &third)
	stage.hears(third.ID, knowledge.Proposal, colleague, "")
	one.must(learning, "reviewStatement", reviewing(third.ID, knowledge.Reviewed, "Right."), &third)
	stage.hears(third.ID, knowledge.Reviewed, colleague, second.ID)
	stage.hears(second.ID, knowledge.Invalid, colleague, "")
	if !slices.Equal(third.Relations, []knowledge.Relation{{Kind: knowledge.Replaces, Statement: second.ID}}) {
		t.Errorf("the last one has the relations %+v", third.Relations)
	}
	expected := []string{
		"created proposal", "created proposal", "replaced invalid", "reviewed reviewed", "created proposal",
		"reviewed reviewed", "replaced invalid",
	}
	if all := stage.changes(); !slices.Equal(all, expected) {
		t.Errorf("proven are %v", all)
	}
}

func TestAStatementEndsWithItsSource(t *testing.T) {
	stage := desk(t)
	object, passage := stage.put("Trips are free.", nil)
	_, kept := stage.put("Trips are long.", nil)
	var both, one retrieval.Statement
	person := stage.writer(employee)
	person.must(learning, "createStatement", saying("Trips are free and long.", nil, passage, kept), &both)
	person.must(learning, "createStatement", saying("Trips are long.", nil, kept), &one)
	second, yes := stage.writer(colleague), reviewing(both.ID, knowledge.Reviewed, "They are free.")
	second.must(learning, "reviewStatement", yes, nil)
	stage.hears(both.ID, knowledge.Proposal, employee, "")
	stage.hears(one.ID, knowledge.Proposal, employee, "")
	stage.hears(both.ID, knowledge.Reviewed, employee, "")
	stage.officer().must(audit, "erase", erasing(wire.NewID(), object), nil)
	stage.hears(both.ID, knowledge.Invalid, employee, "")
	if all := stage.changes(); !slices.Equal(all[3:], []string{"invalidated invalid"}) {
		t.Errorf("proven are %v", all)
	}
	// What was erased may be in these texts as well, so nobody gets them any more.
	const unseen = "k09.invalid.not_found"
	left, err := stage.records.Statements(t.Context(), []wire.ID{both.ID})
	if review := left[both.ID].Review; err != nil || review == nil || len(review.Justification.Data) > 0 {
		t.Errorf("left is %+v, %v", left, err)
	}
	second.refuses(learning, "reviewStatement", yes, unseen)
	second.must(learning, "reviewStatement", reviewing(one.ID, knowledge.Reviewed, "Yes."), nil)
	person.refuses(learning, "createStatement", saying("Trips are free.", nil, passage), unseen)
}

func TestNoStatementWithoutKeysAndProof(t *testing.T) {
	stage := desk(t)
	_, passage := stage.put("Trips are free.", nil)
	person, request := stage.writer(employee), saying("Nobody pays.", nil, passage)
	stage.Vault.Fail("halted.provider")
	person.refuses(learning, "createStatement", request, "k09.halted.keys")
	stage.Vault.Fail("")
	stage.Chain.Fail("halted.provider")
	person.refuses(learning, "createStatement", request, "k09.halted.evidence")
	stage.Chain.Fail("")
	var made retrieval.Statement
	person.must(learning, "createStatement", request, &made)
	stage.Chain.Fail("halted.provider")
	yes := reviewing(made.ID, knowledge.Reviewed, "Yes.")
	stage.writer(colleague).refuses(learning, "reviewStatement", yes, "k09.halted.evidence")
	stage.Chain.Fail("")
	kept, err := stage.records.Statements(t.Context(), []wire.ID{made.ID})
	if err != nil || kept[made.ID].Status != knowledge.Proposal || len(stage.changes()) != 1 {
		t.Errorf("kept is %+v, %v", kept, err)
	}
}
