// Tests of the vectors in the metadata: one model for a generation, one derivative for an object.

package records_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestAGenerationKeepsItsFirstModel(t *testing.T) {
	database, _ := known(t)
	in, err := database.Begin(t.Context(), area)
	if err != nil || in.Model != "" || in.Dimensions != 0 {
		t.Fatalf("a new generation is %+v, %v", in, err)
	}
	first := in
	first.Model, first.Dimensions = "words/1", 512
	second := in
	second.Model, second.Dimensions = "words/2", 1024
	for _, wanted := range []knowledge.Partition{first, second} {
		if chosen, err := database.ChooseModel(t.Context(), wanted); err != nil || chosen != first {
			t.Errorf("after %+v the generation is %+v, %v", wanted, chosen, err)
		}
	}
	if used, err := database.Partition(t.Context(), area); err != nil || used != first {
		t.Errorf("the area uses %+v, %v", used, err)
	}
	unknown := knowledge.Partition{Area: area, Generation: 7, Model: "words/1", Dimensions: 512}
	if chosen, err := database.ChooseModel(t.Context(), unknown); err == nil {
		t.Errorf("a generation that is not there has the model %+v", chosen)
	}
}

func TestVectorsTakeThePlaceOfThoseBefore(t *testing.T) {
	database, wiki := known(t)
	object := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	in := knowledge.Partition{Area: area, Generation: 1}
	saveText(t, database, knowledge.Input{Object: object, Revision: 1}, "one", "two")
	var made []*knowledge.Derivative
	for revision := range 2 {
		made = append(made, &knowledge.Derivative{
			ID: wire.NewID(), Kind: knowledge.VectorIndex, Partition: in, Generator: "words/1", Complete: true,
			Inputs: []knowledge.Input{{Object: object, Revision: revision + 1}}, Evidence: proof(9),
		})
	}
	for _, vectors := range append(made, nil) {
		if err := database.SaveVectors(t.Context(), in, object, vectors); err != nil {
			t.Fatal(err)
		}
		valid, err := database.Derivatives(t.Context(), object)
		if err != nil {
			t.Fatal(err)
		}
		valid = slices.DeleteFunc(valid, func(each knowledge.Derivative) bool {
			return each.Kind != knowledge.VectorIndex
		})
		if (vectors == nil && len(valid) != 0) || (vectors != nil && (len(valid) != 1 || valid[0].ID != vectors.ID)) {
			t.Errorf("after %+v the object has %+v", vectors, valid)
		}
	}
	if left, err := database.Derivatives(t.Context(), object); err != nil || len(left) != 1 {
		t.Errorf("the full text has %+v, %v", left, err)
	}
}

func TestThePassagesInForceComeInTheirOrder(t *testing.T) {
	database, wiki := known(t)
	object := save(t, database, wiki, item, wire.SHA256([]byte("content"))).object.ID
	in := knowledge.Partition{Area: area, Generation: 1}
	saveText(t, database, knowledge.Input{Object: object, Revision: 1}, "one", "two", "three")
	made := saveText(t, database, knowledge.Input{Object: object, Revision: 1}, "two", "one", "four")
	current, err := database.Current(t.Context(), in, object)
	if err != nil {
		t.Fatal(err)
	}
	var found []wire.ID
	for _, each := range current {
		found = append(found, each.Passage.ID)
	}
	if !slices.Equal(found, made) {
		t.Errorf("in force are %v, saved %v", found, made)
	}
	if none, err := database.Current(t.Context(), in, wire.NewID()); err != nil || len(none) != 0 {
		t.Errorf("an unknown object has %+v, %v", none, err)
	}
}
