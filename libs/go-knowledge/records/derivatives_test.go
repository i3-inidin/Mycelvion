// Tests of derivatives and passages: what replaces what, and what a deletion leaves of them.

package records_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// saveText saves passages with these texts for a revision, and returns their IDs.
func saveText(t *testing.T, database *records.Database, of knowledge.Input, texts ...string) []wire.ID {
	t.Helper()
	in, err := database.Begin(t.Context(), area)
	if err != nil || in != (knowledge.Partition{Area: area, Generation: 1}) {
		t.Fatalf("indexes %+v, %v", in, err)
	}
	var ids []wire.ID
	var passages []knowledge.Passage
	for index, text := range texts {
		passage, err := knowledge.Passage{
			Object: of.Object, Revision: of.Revision, Position: index, End: len(text), Text: text,
		}.Identified()
		if err != nil {
			t.Fatal(err)
		}
		ids, passages = append(ids, passage.ID), append(passages, passage)
	}
	var made *knowledge.Derivative
	if len(texts) > 0 {
		made = &knowledge.Derivative{
			ID: wire.NewID(), Kind: knowledge.FulltextIndex, Partition: in, Generator: "tika/4+passages/1",
			Inputs: []knowledge.Input{of}, Complete: true, Evidence: proof(8),
		}
	}
	if err := database.SaveText(t.Context(), in, of, made, passages); err != nil {
		t.Fatal(err)
	}
	return ids
}

// replaced checks which passages of an object others have replaced.
func replaced(t *testing.T, database *records.Database, object wire.ID, expected ...wire.ID) {
	t.Helper()
	slices.Sort(expected)
	in := knowledge.Partition{Area: area, Generation: 1}
	found, err := database.Replaced(t.Context(), in, object)
	if err != nil || !slices.Equal(found, expected) {
		t.Errorf("replaced are %v, %v, expected %v", found, err, expected)
	}
}

func TestPassagesTakeThePlaceOfOthers(t *testing.T) {
	database, wiki := known(t)
	object := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	if none, err := database.Partition(t.Context(), area); err != nil || none.Generation != 0 {
		t.Errorf("indexes before the first text: %+v, %v", none, err)
	}
	old, current := knowledge.Input{Object: object, Revision: 1}, knowledge.Input{Object: object, Revision: 2}
	first := saveText(t, database, old, "one", "two")
	replaced(t, database, object)
	saveText(t, database, old, "one")
	replaced(t, database, object, first[1])
	second := saveText(t, database, current, "one")
	replaced(t, database, object, first...)
	if second[0] == first[0] {
		t.Error("a passage of another revision has the same ID")
	}
	in := knowledge.Partition{Area: area, Generation: 1}
	if err := database.Retire(t.Context(), in, object, []wire.ID{first[0], second[0]}); err != nil {
		t.Fatal(err)
	}
	replaced(t, database, object, first[1])
	made, err := database.Derivatives(t.Context(), object)
	if err != nil || len(made) != 2 {
		t.Fatalf("derivatives %+v, %v", made, err)
	}
	for index, of := range []knowledge.Input{old, current} {
		wanted := knowledge.Derivative{
			ID: made[index].ID, Kind: knowledge.FulltextIndex, Partition: in, Generator: "tika/4+passages/1",
			Inputs: []knowledge.Input{of}, Complete: true, Evidence: proof(8),
		}
		if !reflect.DeepEqual(made[index], wanted) {
			t.Errorf("derivative %+v, saved %+v", made[index], wanted)
		}
	}
	saveText(t, database, current)
	replaced(t, database, object, first[1], second[0])
	if made, err := database.Derivatives(t.Context(), object); err != nil || len(made) != 1 {
		t.Errorf("a revision without text has a derivative: %+v, %v", made, err)
	}
}

func TestWhatADeletionLeavesOfDerivatives(t *testing.T) {
	database, wiki := known(t)
	ctx, made := t.Context(), save(t, database, wiki, item, wire.SHA256([]byte("content")))
	object := made.object.ID
	saveText(t, database, knowledge.Input{Object: object, Revision: 1}, "one")
	if found, err := database.Item(ctx, object); err != nil || found == nil || found.Name != item {
		t.Errorf("the item is %+v, %v", found, err)
	}
	if err := remove(ctx, database, object, knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	if found, err := database.Item(ctx, object); err != nil || found != nil {
		t.Errorf("the deleted item is %+v, %v", found, err)
	}
	if valid, err := database.Derivatives(ctx, object); err != nil || len(valid) != 0 {
		t.Errorf("a derivative is still valid: %+v, %v", valid, err)
	}
	wanted := knowledge.Remains{
		Partitions: []knowledge.Partition{{Area: area, Generation: 1}}, Places: []string{made.revision.Place},
	}
	if left, err := database.Remains(ctx, object); err != nil || !reflect.DeepEqual(left, wanted) {
		t.Errorf("%+v is left, %v", left, err)
	}
	if err := database.Removed(ctx, object); err != nil {
		t.Fatal(err)
	}
	if left, err := database.Remains(ctx, object); err != nil || len(left.Places) != 0 {
		t.Errorf("%+v is left, %v", left, err)
	}
}
