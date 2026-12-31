// Test of the start after a restore of the database (K09 LLD 3.4).

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
)

func TestWhatARestoredDatabaseHasLostIsDeletedFirst(t *testing.T) {
	stage := start(t, wish{subjects: []string{"mycelvion.k09.originals"}})
	taken := stage.must("Trips are free.", nil)
	var event gone
	stage.events.Expect(t, "k09.original.ingested", &event)
	if err := stage.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	// The deletion is proven, and the restored database does not know it.
	calls := stage.Client("k09-ingest", evidence.Provider(stage.Chain.Address), nil)
	place, err := evidence.NewWriter("k09-ingest", calls, servicetest.Catalogue(t, "k09")).Write(
		servicetest.Run(t), evidence.Entry{Type: "w.deletion", Fields: map[string]any{
			"original": taken.Object, "reason": knowledge.DeletedInSource, "deletion_sequence": 1,
		}})
	if err != nil {
		t.Fatal(err)
	}
	stage.Chain.Fail("halted.provider")
	stage.unit = stage.Start(component(), stage.settings)
	stage.address = "https://" + stage.unit.Log.Attribute(t, "ready", "address")
	knowledgetest.Await(t, "the refusal", func() bool {
		_, refused := stage.deliver("Trips cost something.", nil)
		return refused != nil && refused.Code == "k09.halted.deletions"
	})
	report := stage.unit.Report()
	if report.Ready || !slices.ContainsFunc(report.Reasons, func(reason string) bool {
		return strings.HasPrefix(reason, "deletions")
	}) {
		t.Errorf("the unit reports %+v", report)
	}
	stage.Chain.Fail("")
	stage.unit.Address()
	if stage.events.Expect(t, "k09.original.deleted", &event); event != (gone{taken.Object, 1, place}) {
		t.Errorf("event %+v", event)
	}
	if again := stage.must("Trips are free.", nil); again.Object == taken.Object {
		t.Errorf("the deleted object is there again: %+v", again)
	}
	if deletion, refused := stage.delete(connector); refused != nil || deletion.Sequence != 2 {
		t.Errorf("the next deletion is %+v, %+v", deletion, refused)
	}
}
