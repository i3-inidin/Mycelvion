// Tests of what K09 finds about a person, and of the proofs of an erasure.

package records_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const other = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp49")

// turn gives an object new rights.
func turn(t *testing.T, database *records.Database, object wire.ID, rights knowledge.Rights) {
	t.Helper()
	item, err := database.Item(t.Context(), object)
	if err != nil || item == nil {
		t.Fatalf("object %+v, %v", item, err)
	}
	item.Rights++
	rights.Version, rights.Evidence = item.Rights, proof(6)
	if err := database.SaveRights(t.Context(), object, rights); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveObject(t.Context(), *item); err != nil {
		t.Fatal(err)
	}
}

func TestWhatBelongsToAPersonIsFound(t *testing.T) {
	database, first, second := spaced(t)
	statement := say(t, database, second).ID
	find := func(person wire.Pseudonym, after wire.ID, limit int) (ids []wire.ID) {
		t.Helper()
		found, err := database.Personal(t.Context(), person, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		for _, each := range found {
			if each.Statement != (each.ID == statement) || each.Created.IsZero() {
				t.Errorf("found %+v", each)
			}
			ids = append(ids, each.ID)
		}
		return ids
	}
	if found := find(reader, "", 10); !slices.Equal(found, []wire.ID{first, second, statement}) {
		t.Errorf("found %v", found)
	}
	if found := find(reader, first, 1); !slices.Equal(found, []wire.ID{second}) {
		t.Errorf("the next one is %v", found)
	}
	// Nobody has read yet who owns the first one now. The second one has somebody else as its owner, and
	// whoever may read it is not the owner.
	stale := knowledge.NewRights(nil, nil, "")
	stale.Stale = true
	turn(t, database, first, stale)
	turn(t, database, second, knowledge.NewRights(nil, []wire.Pseudonym{reader}, other))
	if found := find(reader, "", 10); !slices.Equal(found, []wire.ID{first, statement}) {
		t.Errorf("after the changes there are %v", found)
	}
	held, err := database.HoldOwned(t.Context(), other, 10)
	if err != nil || !slices.Equal(held, []wire.ID{second}) {
		t.Errorf("held are %v, %v", held, err)
	}
	if held, err = database.HoldOwned(t.Context(), "p-nobody", 10); err != nil || len(held) != 0 {
		t.Errorf("nobody has %v, %v", held, err)
	}
}

// The erasure of an object takes what others have, too: K17 has to know whom it concerns.
func TestWhoseDataGoesWithAnObject(t *testing.T) {
	database, first, second := spaced(t)
	say(t, database, second)
	stale := knowledge.NewRights(nil, nil, "")
	stale.Stale = true
	turn(t, database, first, stale)
	turn(t, database, second, knowledge.NewRights(nil, []wire.Pseudonym{reader}, other))
	check := func(wanted map[wire.ID][]wire.Pseudonym) {
		t.Helper()
		found, err := database.Concerned(t.Context(), []wire.ID{first, second, wire.NewID()})
		if err != nil || !maps.EqualFunc(found, wanted, slices.Equal[[]wire.Pseudonym]) {
			t.Errorf("concerned are %v, %v, not %v", found, err, wanted)
		}
	}
	check(map[wire.ID][]wire.Pseudonym{first: {reader}, second: {reader, other}})
	// Now nobody owns the first one, and whoever may read it is not concerned. The second one is gone.
	turn(t, database, first, knowledge.NewRights(nil, []wire.Pseudonym{reader}, ""))
	if err := database.Delete(t.Context(), knowledge.Deletion{
		Sequence: 1, Object: second, Reason: knowledge.Erasure, Time: wire.Now().Time, Evidence: proof(20),
	}); err != nil {
		t.Fatal(err)
	}
	check(map[wire.ID][]wire.Pseudonym{first: {}})
}

func TestTheProofsOfAnErasureEndWithTheLastOne(t *testing.T) {
	database, wiki := known(t)
	request := wire.NewID()
	for number := range int64(4) {
		object := save(t, database, wiki, string(wire.NewID()), wire.SHA256([]byte("a"))).object.ID
		if err := database.Delete(t.Context(), knowledge.Deletion{
			Sequence: number + 1, Object: object, Reason: knowledge.Erasure, Request: request, Time: wire.Now().Time,
			Evidence: proof(uint64(number) + 20),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for limit, wanted := range map[int][]wire.EvidenceRef{
		4: {proof(20), proof(21), proof(22), proof(23)},
		3: {proof(20), proof(21), proof(23)},
	} {
		if found, err := database.Proven(t.Context(), request, limit); err != nil || !slices.Equal(found, wanted) {
			t.Errorf("at most %d: %v, %v", limit, found, err)
		}
	}
	if found, err := database.Proven(t.Context(), wire.NewID(), 3); err != nil || len(found) != 0 {
		t.Errorf("for another request: %v, %v", found, err)
	}
	if left, err := database.Personal(t.Context(), reader, "", 10); err != nil || len(left) != 0 {
		t.Errorf("after the erasure there is %v, %v", left, err)
	}
}
