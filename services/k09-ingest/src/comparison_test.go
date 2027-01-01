// Test of the comparison with the real programs: what an index holds of an object that nobody knows goes, and
// everything else stays (K09 LLD 3.4).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestTextsThatBelongToNothingLeaveTheIndexes(t *testing.T) {
	stage := derive(t)
	stage.must("Trips are free.", nil)
	stage.near("trips", "Trips are free.")
	stage.idle(0)
	ctx := servicetest.Run(t)
	in, err := stage.records.Partition(ctx, area)
	if err != nil {
		t.Fatal(err)
	}
	passage, err := knowledge.Passage{
		Object: wire.NewID(), Revision: 1, End: 16, Text: "Trips were free.", Language: "en",
	}.Identified()
	if err != nil {
		t.Fatal(err)
	}
	stray := []knowledge.Entry{{Passage: passage, Source: stage.source.ID}}
	if err := stage.index.Put(ctx, in, stray); err != nil {
		t.Fatal(err)
	}
	if err := stage.vectors.Put(ctx, in, stray, [][]float32{knowledgetest.VectorOf("trips")}); err != nil {
		t.Fatal(err)
	}
	stage.finds("were", "Trips were free.")
	// Otherwise it would be the turn of this generation only in a day.
	if err := stage.records.EndComparison(ctx, in, 0); err != nil {
		t.Fatal(err)
	}
	knowledgetest.Await(t, "the removal", func() bool {
		entry, err := stage.index.Get(ctx, in, passage.ID)
		return err == nil && entry == nil
	})
	stage.idle(0)
	stage.near("trips", "Trips are free.")
	stage.finds("trips", "Trips are free.")
}
