// Tests of the deletion log and of erasures over the contract (K09 LLD 3.4).

package main

import (
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
)

const (
	audit     = "audit"
	following = "system.deletions"
)

// gone is a deletion as other components see it.
type gone struct {
	Object   wire.ID          `json:"object"`
	Sequence int64            `json:"sequence"`
	Reason   knowledge.Reason `json:"reason"`
	Deleted  wire.Timestamp   `json:"deleted"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// outcome is the answer to an erasure.
type outcome struct {
	Erased  []gone    `json:"erased"`
	Unknown []wire.ID `json:"unknown"`
}

// deletionEntry has the fields of the evidence type w.deletion.
type deletionEntry struct {
	Original wire.ID          `json:"original"`
	Reason   knowledge.Reason `json:"reason"`
	Request  wire.ID          `json:"request"`
	Decision string           `json:"decision"`
	Sequence int64            `json:"deletion_sequence"`
}

// deletedEvent is what the event about a deletion says.
type deletedEvent struct {
	Object   wire.ID          `json:"object"`
	Sequence int64            `json:"deletion_sequence"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// erasing asks for objects to be erased. The decision is proven somewhere.
func erasing(request wire.ID, objects ...wire.ID) client.Input {
	return client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}},
		Body:   map[string]any{"request": request, "decision": somewhere, "objects": objects},
	}
}

// officer returns the calls of K17 for the person who has decided about a request.
func (s *stage) officer() *caller {
	s.t.Helper()
	return s.from("k17", &callctx.Token{Subject: administrator, Area: area, Scope: "read:knowledge"})
}

// checkErased checks that exactly these deletions are proven, and that the others are told.
func (s *stage) checkErased(request wire.ID, erased []gone) {
	s.t.Helper()
	entries := s.Chain.Entries("w.deletion")
	if len(entries) != len(erased) {
		s.t.Fatalf("%d deletions are proven instead of %d", len(entries), len(erased))
	}
	for index, each := range erased {
		fields := decode[deletionEntry](s.t, entries[index].Fields)
		wanted := deletionEntry{each.Object, knowledge.Erasure, request, somewhere.Form(), each.Sequence}
		if fields != wanted || entries[index].Principal != administrator {
			s.t.Errorf("proven is %+v, %+v", entries[index], fields)
		}
		var event deletedEvent
		s.expect("k09.original.deleted", &event)
		if event != (deletedEvent{each.Object, each.Sequence, each.Evidence}) {
			s.t.Errorf("event %+v", event)
		}
	}
}

func TestAnErasureIsProvenAndInEffectAtOnce(t *testing.T) {
	stage := furnishWith(t, func(around *stage) {
		around.events = knowledgetest.Listen(t, around.Installation, publisher, "mycelvion.k09.originals")
		maps.Copy(around.settings, around.events.Settings)
	})
	first, passage := stage.put("Trips are free.", nil)
	second, _ := stage.put("Trips are long.", nil)
	_, kept := stage.put("Trips are few.", nil)
	request, nobody := wire.NewID(), wire.NewID()
	var done outcome
	stage.officer().must(audit, "erase", erasing(request, first, second, nobody, first), &done)
	if len(done.Erased) != 2 || !slices.Equal(done.Unknown, []wire.ID{nobody}) {
		t.Fatalf("erased %+v", done)
	}
	stage.checkErased(request, done.Erased)
	found := stage.ask(employee, "trips")
	if len(found.Evidence) != 1 || found.Evidence[0].Passage != kept || found.Snapshot.Watermark != 2 {
		t.Errorf("after the erasure the answer is %+v", found)
	}
	stage.as(employee, area).refuses(question, "getPassage", cited(passage), "k09.invalid.not_found")
}

func TestAnErasureIsDoneOnce(t *testing.T) {
	stage := furnish(t)
	object, _ := stage.put("Trips are free.", nil)
	request, officer := wire.NewID(), stage.officer()
	asked := erasing(request, object)
	var done, repeated, again outcome
	officer.must(audit, "erase", asked, &done)
	officer.must(audit, "erase", asked, &repeated)
	// Another request about the same object gets its deletion.
	officer.must(audit, "erase", erasing(wire.NewID(), object), &again)
	if len(done.Erased) != 1 || !reflect.DeepEqual(repeated, done) || !reflect.DeepEqual(again, done) {
		t.Errorf("answered are %+v, %+v and %+v", done, repeated, again)
	}
	other := erasing(request, wire.NewID())
	other.Header = asked.Header
	officer.refuses(audit, "erase", other, "k09.conflict.idempotency")
	stage.Chain.Only(t, "w.deletion")
}

// K17 asks whose data an erasure takes before it decides, because only K17 knows the legal holds.
func TestK17LearnsWhoseDataAnErasureTakes(t *testing.T) {
	stage := deskWith(t, func(*stage) {})
	object, passage := stage.put("Trips are free.", func(item *knowledge.Object, rights *knowledge.Rights) {
		shared(item, rights)
		rights.Owner = administrator
	})
	nobodys, _ := stage.put("Trips are long.", nil)
	elsewhere, _ := stage.put("Trips are few.", func(item *knowledge.Object, _ *knowledge.Rights) {
		item.Area = "legal"
	})
	var made retrieval.Statement
	stage.writer(employee).must(learning, "createStatement", saying("Nobody pays.", nil, passage), &made)
	review := reviewing(made.ID, knowledge.Reviewed, "I have asked.")
	stage.writer(colleague).must(learning, "reviewStatement", review, nil)
	officer, unknown := stage.officer(), wire.NewID()
	about := func(objects ...wire.ID) client.Input { return client.Input{Body: map[string]any{"objects": objects}} }
	check := func(wanted map[wire.ID][]wire.Pseudonym, wantedGone ...wire.ID) {
		t.Helper()
		var answer struct {
			Affected []struct {
				Object  wire.ID          `json:"object"`
				Persons []wire.Pseudonym `json:"persons"`
			} `json:"affected"`
			Gone []wire.ID `json:"gone"`
		}
		officer.must(audit, "listAffected", about(object, nobodys, unknown), &answer)
		found := map[wire.ID][]wire.Pseudonym{}
		for _, each := range answer.Affected {
			found[each.Object] = each.Persons
		}
		if !maps.EqualFunc(found, wanted, slices.Equal[[]wire.Pseudonym]) || !slices.Equal(answer.Gone, wantedGone) {
			t.Errorf("answered is %+v", answer)
		}
	}
	concerned := []wire.Pseudonym{administrator, employee, colleague}
	check(map[wire.ID][]wire.Pseudonym{object: concerned, nobodys: {}}, unknown)
	officer.must(audit, "erase", erasing(wire.NewID(), object), nil)
	check(map[wire.ID][]wire.Pseudonym{nobodys: {}}, object, unknown)
	officer.refuses(audit, "listAffected", about(nobodys, elsewhere), "k09.forbidden.denied")
	stage.from("k05", officer.token).refuses(audit, "listAffected", about(nobodys), "k09.forbidden.edge")
}

func TestAnErasureIsCompleteOrNothing(t *testing.T) {
	stage := furnish(t)
	object, passage := stage.put("Trips are free.", nil)
	elsewhere, _ := stage.put("Trips are long.", func(item *knowledge.Object, _ *knowledge.Rights) {
		item.Area = "legal"
	})
	officer := stage.officer()
	officer.refuses(audit, "erase", erasing(wire.NewID(), object, elsewhere), "k09.forbidden.denied")
	stage.Chain.Fail("halted.provider")
	officer.refuses(audit, "erase", erasing(wire.NewID(), object), "k09.halted.evidence")
	stage.Chain.Fail("")
	stage.as(employee, area).must(question, "getPassage", cited(passage), nil)
	if entries := stage.Chain.Entries("w.deletion"); len(entries) != 0 {
		t.Errorf("proven is %+v", entries)
	}
}

func TestWhoFollowsTheDeletionsMissesNone(t *testing.T) {
	stage := furnish(t)
	follower, officer := stage.from("k12", nil), stage.officer()
	read := func(query url.Values) (numbers []int64, watermark int64) {
		t.Helper()
		var answer struct {
			Deletions []gone `json:"deletions"`
			Watermark int64  `json:"watermark"`
		}
		follower.must(following, "listDeletions", client.Input{Query: query}, &answer)
		for _, each := range answer.Deletions {
			if each.Reason != knowledge.Erasure || each.Deleted.IsZero() || each.Evidence.Hash == "" {
				t.Errorf("deletion %+v", each)
			}
			numbers = append(numbers, each.Sequence)
		}
		return numbers, answer.Watermark
	}
	if numbers, watermark := read(nil); numbers != nil || watermark != 0 {
		t.Errorf("before the first deletion there are %v until %d", numbers, watermark)
	}
	for range 3 {
		object, _ := stage.put("Trips are free.", nil)
		officer.must(audit, "erase", erasing(wire.NewID(), object), nil)
	}
	for _, step := range []struct {
		query    url.Values
		expected []int64
	}{
		{nil, []int64{1, 2, 3}},
		{url.Values{"after": {"1"}, "limit": {"1"}}, []int64{2}},
		{url.Values{"after": {"3"}}, nil},
	} {
		if numbers, watermark := read(step.query); !slices.Equal(numbers, step.expected) || watermark != 3 {
			t.Errorf("%v finds %v until %d", step.query, numbers, watermark)
		}
	}
}

func TestAHolderComparesWhatItCites(t *testing.T) {
	stage := deskWith(t, func(*stage) {})
	object, passage := stage.put("Trips are free.", shared)
	erased, _ := stage.put("Trips are long.", nil)
	stage.officer().must(audit, "erase", erasing(wire.NewID(), erased), nil)
	person, second := stage.writer(employee), stage.writer(colleague)
	var old, rejected, now retrieval.Statement
	person.must(learning, "createStatement", saying("Nobody pays.", nil, passage), &old)
	person.must(learning, "createStatement", saying("Some pay.", nil, passage), &rejected)
	second.must(learning, "createStatement", saying("No one pays.", replacingIt(old.ID), passage), &now)
	second.must(learning, "reviewStatement", reviewing(rejected.ID, knowledge.Rejected, "No."), nil)
	type reference struct {
		ID    wire.ID            `json:"id"`
		State knowledge.Standing `json:"state"`
	}
	expected := []reference{
		{object, knowledge.InForce}, {erased, knowledge.Deleted}, {old.ID, knowledge.Ended},
		{rejected.ID, knowledge.Ended}, {now.ID, knowledge.InForce}, {wire.NewID(), knowledge.Unknown},
	}
	var asked []wire.ID
	for _, each := range expected {
		asked = append(asked, each.ID)
	}
	var answer struct {
		References []reference `json:"references"`
	}
	input := client.Input{Body: map[string]any{"references": asked}}
	stage.from("k05", nil).must(following, "checkReferences", input, &answer)
	if !slices.Equal(answer.References, expected) {
		t.Errorf("answered is %+v, expected %+v", answer.References, expected)
	}
	stage.from("k17", nil).refuses(following, "checkReferences", input, "k09.forbidden.edge")
	stage.from("k05", nil).refuses(question, "checkReferences", input, "k09.invalid.request")
}

func TestNothingErasedIsGivenOutAfterARestore(t *testing.T) {
	stage := furnish(t)
	object, _ := stage.put("Trips are free.", nil)
	_, kept := stage.put("Trips are long.", nil)
	if err := stage.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	// The erasure is proven, and the restored database does not know it.
	calls := stage.Client("k09", evidence.Provider(stage.Chain.Address), nil)
	_, err := evidence.NewWriter("k09", calls, servicetest.Catalogue(t, "k09")).Write(
		servicetest.Run(t), evidence.Entry{Type: "w.deletion", Fields: map[string]any{
			"original": object, "reason": knowledge.Erasure, "request": wire.NewID(), "deletion_sequence": 1,
		}})
	if err != nil {
		t.Fatal(err)
	}
	stage.Chain.Fail("halted.provider")
	stage.unit = stage.Start(component(), stage.settings)
	stage.address = "https://" + stage.unit.Log.Attribute(t, "ready", "address")
	person := stage.as(employee, area)
	knowledgetest.Await(t, "the refusal", func() bool {
		refused := person.call(question, "retrieve", asking("trips", nil), nil)
		return refused != nil && refused.Code == "k09.halted.deletions"
	})
	stage.Chain.Fail("")
	stage.unit.Address()
	found := stage.ask(employee, "trips")
	if len(found.Evidence) != 1 || found.Evidence[0].Passage != kept || found.Snapshot.Watermark != 1 {
		t.Errorf("after the restore the answer is %+v", found)
	}
}
