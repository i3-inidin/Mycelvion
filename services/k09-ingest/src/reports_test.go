// Tests of what else connectors report: deletions, and how far their synchronisation is (K09 LLD 3.4).

package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// gone is the answer to a deletion, and what the event about it says.
type gone struct {
	Object   wire.ID          `json:"object"`
	Sequence int64            `json:"deletion_sequence"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// delete reports that the document was deleted in the source.
func (s *stage) delete(workload string) (deletion gone, refused *problem.Problem) {
	s.t.Helper()
	path := map[string]string{"source": string(s.source.ID), "external_id": document}
	_, refused = s.call(workload, "deleteItem", client.Input{Path: path}, &deletion)
	return deletion, refused
}

func TestADeletionIsProvenOnce(t *testing.T) {
	stage := start(t, wish{subjects: []string{"mycelvion.k09.originals"}})
	if _, refused := stage.delete(connector); refused == nil || refused.Code != "k09.invalid.not_found" {
		t.Errorf("the deletion of nothing is answered with %+v", refused)
	}
	taken := stage.must("Trips are free.", nil)
	if _, refused := stage.delete("k09-connector-mail"); refused == nil || refused.Code != "k09.forbidden.source" {
		t.Errorf("another connector is answered with %+v", refused)
	}
	// Also a source that takes nothing any more loses what is deleted.
	stage.source.Stopped = true
	stage.save()
	deletion, refused := stage.delete(connector)
	if refused != nil || deletion.Object != taken.Object || deletion.Sequence != 1 {
		t.Fatalf("deletion %+v, %+v", deletion, refused)
	}
	if again, _ := stage.delete(connector); again != deletion {
		t.Errorf("the repeat is answered with %+v", again)
	}
	fields := decode[struct {
		Original wire.ID `json:"original"`
		Reason   string  `json:"reason"`
		Sequence int64   `json:"deletion_sequence"`
	}](t, stage.Chain.Only(t, "w.deletion").Fields)
	if fields.Original != taken.Object || fields.Reason != "source_deleted" || fields.Sequence != 1 {
		t.Errorf("proven %+v", fields)
	}
	var event gone
	stage.events.Expect(t, "k09.original.ingested", &event)
	if stage.events.Expect(t, "k09.original.deleted", &event); event != deletion {
		t.Errorf("event %+v", event)
	}
	if object, _, _ := stage.stored(); object != nil {
		t.Errorf("object %+v", object)
	}
}

func TestErasedContentIsNotTakenAgain(t *testing.T) {
	stage := start(t, wish{})
	first := stage.must("Trips are free.", nil)
	if _, refused := stage.delete(connector); refused != nil {
		t.Fatalf("%+v", refused)
	}
	again := stage.must("Trips are free.", nil)
	if again.Object == first.Object || again.Revision != 1 {
		t.Errorf("what was deleted in its source comes back as %+v", again)
	}
	err := stage.records.Write(t.Context(), func(ctx context.Context) error {
		return stage.records.Delete(ctx, knowledge.Deletion{
			Sequence: 2, Object: again.Object, Reason: knowledge.Erasure, Time: time.Now(), Evidence: again.Evidence,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	stage.refuses("Trips are free.", nil, "conflict.erased")
	if changed := stage.must("Trips cost something.", nil); changed.Object == again.Object {
		t.Errorf("the changed content belongs to the erased object: %+v", changed)
	}
}

func TestAConnectorFindsItsPlaceAgain(t *testing.T) {
	stage := start(t, wish{subjects: []string{"mycelvion.k09.sources"}})
	path := map[string]string{"source": string(stage.source.ID)}
	var before, after knowledge.Sync
	if _, refused := stage.call(connector, "getSyncState", client.Input{Path: path}, &before); refused != nil {
		t.Fatalf("%+v", refused)
	}
	if before.DeltaToken != "" || before.OpenContainers != nil {
		t.Errorf("before the first sync there is %+v", before)
	}
	for _, step := range []struct {
		full  bool
		state knowledge.State
	}{{false, knowledge.Syncing}, {true, knowledge.Ready}} {
		report := map[string]any{
			"delta_token": "7", "open_containers": []string{"sites/9"},
			"complete_until": wire.At(time.Now().Add(time.Hour)),
		}
		if step.full {
			report["last_full_sync"] = "2026-12-01T10:00:00Z"
		}
		status, refused := stage.call(connector, "putSyncState", client.Input{Path: path, Body: report}, nil)
		if status != http.StatusNoContent {
			t.Fatalf("%+v", refused)
		}
		var event struct {
			Source wire.ID         `json:"source"`
			State  knowledge.State `json:"state"`
		}
		stage.events.Expect(t, "k09.source.state", &event)
		if event.Source != stage.source.ID || event.State != step.state {
			t.Errorf("event %+v instead of %s", event, step.state)
		}
	}
	if _, refused := stage.call(connector, "getSyncState", client.Input{Path: path}, &after); refused != nil {
		t.Fatalf("%+v", refused)
	}
	if after.DeltaToken != "7" || len(after.OpenContainers) != 1 || after.CompleteUntil.After(time.Now()) {
		t.Errorf("kept %+v", after)
	}
	_, refused := stage.call("k09-connector-mail", "getSyncState", client.Input{Path: path}, nil)
	if refused == nil || refused.Code != "k09.forbidden.source" {
		t.Errorf("another connector is answered with %+v", refused)
	}
}
