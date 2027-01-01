// Tests of the comparison: what belongs to nothing that is there, and whose turn it is.

package records_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestOnlyWhatBelongsToNothingIsRemoved(t *testing.T) {
	database, kept, deleted := spaced(t)
	inForce, ended := say(t, database, kept), say(t, database, kept)
	ended.Status = knowledge.Invalid
	if err := database.SaveStatements(t.Context(), ended); err != nil {
		t.Fatal(err)
	}
	if err := remove(t.Context(), database, deleted, knowledge.Erasure); err != nil {
		t.Fatal(err)
	}
	unknown := wire.NewID()
	everything := []wire.ID{kept, deleted, inForce.ID, ended.ID, unknown}
	strays := func(expected int) {
		t.Helper()
		if count, err := database.RemoveStrays(t.Context(), everything); err != nil || count != expected {
			t.Errorf("%d strays, %v, expected %d", count, err, expected)
		}
	}
	// The removal of the deleted object is ordered already.
	strays(2)
	strays(0)
	removed := map[wire.ID]bool{}
	for range 3 {
		job := take(t, database, knowledge.Remove, true)
		if err := database.Finish(t.Context(), job); err != nil {
			t.Fatal(err)
		}
		removed[job.Object] = true
	}
	if !removed[deleted] || !removed[ended.ID] || !removed[unknown] {
		t.Errorf("removed were %v", removed)
	}
	// Whatever an index still has of them is found again the next time.
	strays(3)
	if count, err := database.RemoveStrays(t.Context(), nil); err != nil || count != 0 {
		t.Errorf("%d strays among nothing, %v", count, err)
	}
}

func TestADeletionGoesTogetherWithTheRemovalOfAStray(t *testing.T) {
	database, _ := known(t)
	lost := wire.NewID()
	if count, err := database.RemoveStrays(t.Context(), []wire.ID{lost}); err != nil || count != 1 {
		t.Fatalf("%d strays, %v", count, err)
	}
	if err := remove(t.Context(), database, lost, knowledge.Erasure); err != nil {
		t.Fatal(err)
	}
	pending(t, database, knowledge.Remove, 1, 0)
	take(t, database, knowledge.Remove, true)
}

func TestEachGenerationIsComparedInItsTurn(t *testing.T) {
	database, _ := known(t)
	in, err := database.Begin(t.Context(), area)
	if err != nil {
		t.Fatal(err)
	}
	due := func(expected bool) {
		t.Helper()
		found, err := database.TakeComparison(t.Context(), time.Hour)
		if err != nil || (found != nil) != expected || found != nil && *found != in {
			t.Errorf("due is %+v, %v", found, err)
		}
	}
	due(false)
	if err := database.EndComparison(t.Context(), in, 0); err != nil {
		t.Fatal(err)
	}
	due(true)
	due(false)
}
