// Tests of the look-up of what an index found.

package records_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestFoundPassagesAreKnownWithTheirRevision(t *testing.T) {
	database, wiki := known(t)
	kept := save(t, database, wiki, item, wire.SHA256([]byte("content")))
	object, in := kept.object.ID, knowledge.Partition{Area: area, Generation: 1}
	old := saveText(t, database, knowledge.Input{Object: object, Revision: 1}, "one")[0]
	next := kept.revision
	next.Number = 2
	if err := database.SaveRevision(t.Context(), next); err != nil {
		t.Fatal(err)
	}
	current := saveText(t, database, knowledge.Input{Object: object, Revision: 2}, "one", "two")
	found, err := database.Passages(t.Context(), in, append(current, old, wire.NewID()))
	if err != nil || len(found) != 3 {
		t.Fatalf("%+v, %v", found, err)
	}
	hash, err := knowledge.Passage{Text: "two"}.Hash()
	if err != nil {
		t.Fatal(err)
	}
	second := found[current[1]]
	expected := knowledge.KnownPassage{
		Passage: knowledge.Passage{ID: current[1], Object: object, Revision: 2, Position: 1, End: 3}, Hash: hash,
		Current: true, Modified: second.Modified, MediaType: kept.revision.MediaType,
	}
	if second != expected || second.Modified.IsZero() {
		t.Errorf("the second passage is %+v, expected %+v", second, expected)
	}
	if found[old].Current || found[old].Passage.Revision != 1 {
		t.Errorf("the passage of the old revision is %+v", found[old])
	}
	other := knowledge.Partition{Area: area, Generation: 2}
	if found, err := database.Passages(t.Context(), other, current); err != nil || len(found) != 0 {
		t.Errorf("another generation knows %+v, %v", found, err)
	}
}

func TestItemsComeWithTheLastRightsSomebodyRead(t *testing.T) {
	database, wiki := known(t)
	first := save(t, database, wiki, item, wire.SHA256([]byte("1")))
	second := save(t, database, wiki, "b", wire.SHA256([]byte("2")))
	ids := []wire.ID{first.object.ID, second.object.ID}
	stale := knowledge.Rights{Version: first.object.Rights + 1, Stale: true, Evidence: proof(9)}
	if err := database.SaveRights(t.Context(), first.object.ID, stale); err != nil {
		t.Fatal(err)
	}
	rights, err := database.LastRights(t.Context(), append(ids, wire.NewID()))
	if err != nil || len(rights) != 2 || rights[ids[0]].Version != first.object.Rights || rights[ids[0]].Stale {
		t.Errorf("rights %+v, %v", rights, err)
	}
	objects, err := database.Items(t.Context(), append(ids, wire.NewID()))
	if err != nil || !reflect.DeepEqual(slices.Sorted(maps.Keys(objects)), slices.Sorted(slices.Values(ids))) {
		t.Errorf("objects %+v, %v", objects, err)
	}
	if err := database.Delete(t.Context(), knowledge.Deletion{
		Sequence: 1, Object: ids[1], Reason: knowledge.Administration, Evidence: proof(10),
	}); err != nil {
		t.Fatal(err)
	}
	if objects, err := database.Items(t.Context(), ids); err != nil || len(objects) != 1 {
		t.Errorf("after the deletion: %+v, %v", objects, err)
	}
}
