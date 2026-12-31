// Tests of what can still be cited.

package records_test

import (
	"maps"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestOnlyWhatIsInForceCanStillBeCited(t *testing.T) {
	database, first, second := spaced(t)
	expected := map[wire.ID]knowledge.Standing{
		first: knowledge.InForce, second: knowledge.Deleted, wire.NewID(): knowledge.Unknown,
	}
	for status, standing := range map[knowledge.Status]knowledge.Standing{
		knowledge.Proposal: knowledge.InForce, knowledge.Authoritative: knowledge.InForce,
		knowledge.Invalid: knowledge.Ended, knowledge.Rejected: knowledge.Ended,
	} {
		made := say(t, database, first)
		made.Status = status
		if err := database.SaveStatements(t.Context(), made); err != nil {
			t.Fatal(err)
		}
		expected[made.ID] = standing
	}
	if err := remove(t.Context(), database, second, knowledge.DeletedInSource); err != nil {
		t.Fatal(err)
	}
	// A restored database learns of the deletion of an object that it does not know.
	lost := knowledge.Deletion{Sequence: 2, Object: wire.NewID(), Reason: knowledge.Erasure, Evidence: proof(9)}
	if err := database.Delete(t.Context(), lost); err != nil {
		t.Fatal(err)
	}
	expected[lost.Object] = knowledge.Deleted
	var ids []wire.ID
	for id := range expected {
		ids = append(ids, id)
	}
	found, err := database.Standings(t.Context(), ids)
	if err != nil || !maps.Equal(found, expected) {
		t.Errorf("standings %v, %v, expected %v", found, err, expected)
	}
}
