// Tests of taking in items (K09 LLD 3.1).

package main

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// proven has the fields of w.ingest.
type proven struct {
	Source    wire.ID        `json:"source"`
	Original  wire.ID        `json:"original"`
	Revision  int            `json:"revision"`
	Content   wire.Hash      `json:"content_hash"`
	Mode      knowledge.Mode `json:"rights_mode"`
	Rights    int            `json:"rights_version"`
	DataClass string         `json:"data_class"`
}

// told has the data of the event k09.original.ingested.
type told struct {
	Object   wire.ID          `json:"object"`
	Revision int              `json:"revision"`
	Area     wire.Area        `json:"area"`
	Content  wire.Hash        `json:"content_hash"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

func TestAnItemIsTakenInWithProofAndEvent(t *testing.T) {
	stage := start(t, wish{subjects: []string{"mycelvion.k09.originals"}})
	hash := wire.SHA256([]byte("Trips are free."))
	taken := stage.must("Trips are free.", map[string]any{"content_hash": hash})
	expected := ingest.Taken{
		Object: taken.Object, Revision: 1, Rights: 1, DataClass: "confidential", Indexed: true, Unknown: 1,
		Evidence: taken.Evidence, New: true,
	}
	if taken != expected || taken.Object == "" {
		t.Errorf("taken %+v", taken)
	}
	fields := decode[proven](t, stage.Chain.Only(t, "w.ingest").Fields)
	if fields != (proven{stage.source.ID, taken.Object, 1, hash, knowledge.TakenOver, 1, "confidential"}) {
		t.Errorf("proven %+v", fields)
	}
	var event told
	stage.events.Expect(t, "k09.original.ingested", &event)
	if event != (told{taken.Object, 1, area, hash, taken.Evidence}) {
		t.Errorf("event %+v", event)
	}
	if waiting, err := stage.records.Backlog(t.Context(), 10); err != nil || waiting != 1 {
		t.Errorf("%d waiting, %v", waiting, err)
	}
}

func TestAnItemIsKeptWithItsReaders(t *testing.T) {
	stage := start(t, wish{})
	taken := stage.must("Trips are free.", nil)
	object, revision, rights := stage.stored()
	if object.ID != taken.Object || object.Evidence != taken.Evidence || object.Container != "sites/7" {
		t.Errorf("object %+v", object)
	}
	if revision.Size != 15 || revision.Place == "" || len(revision.Wrapped) == 0 {
		t.Errorf("revision %+v", revision)
	}
	if !slices.Equal(rights.Groups, []string{"staff"}) || !slices.Equal(rights.Persons, []wire.Pseudonym{clerk}) {
		t.Errorf("rights %+v", rights)
	}
	if uses := stage.Vault.Used("wrap k09.data"); uses != 1 {
		t.Errorf("%d data keys", uses)
	}
}

// step is one delivery in a row of them. What it does not name is as in the one before.
type step struct {
	name string
	own  map[string]any
	text string
	// isNew says that the content is a new revision, proven that the step leaves an entry.
	isNew  bool
	proven bool
}

func TestEveryChangeIsProvenAndNothingElse(t *testing.T) {
	stage := start(t, wish{})
	content, own, revision, entries := "", map[string]any{}, 0, 0
	for _, step := range []step{
		{name: "new", text: "first", isNew: true, proven: true},
		{name: "the same"},
		{name: "touched", own: map[string]any{"modified": "2026-12-02T10:00:00Z", "source_version": "8"}},
		{name: "another title", own: map[string]any{"title": "Rules for trips"}, proven: true},
		{name: "moved", own: map[string]any{"container": "sites/8"}, proven: true},
		{name: "written by a guest", own: map[string]any{"external_author": true}, proven: true},
		{name: "another label", own: map[string]any{"sensitivity_label": "Public"}, proven: true},
		{name: "another language", own: map[string]any{"language": "en"}, proven: true},
		{name: "the same again"},
		{name: "changed", text: "second", isNew: true, proven: true},
		{name: "back to what it was", text: "first", isNew: true, proven: true},
	} {
		maps.Copy(own, step.own)
		content = cmp.Or(step.text, content)
		if step.isNew {
			revision++
		}
		if step.proven {
			entries++
		}
		stage.follow(step, content, own, revision, entries)
	}
	object, last, _ := stage.stored()
	if object.Container != "sites/8" || object.DataClass != "public" || !*object.ExternalAuthor {
		t.Errorf("object %+v", object)
	}
	if last.Language != "en" || last.SourceVersion != "8" {
		t.Errorf("revision %+v", last)
	}
	if entries := stage.Chain.Entries("w.rights"); len(entries) != 1 {
		t.Errorf("%d entries about rights that never changed", len(entries))
	}
}

// follow carries out a step and checks the revision and the number of entries after it.
func (s *stage) follow(step step, content string, own map[string]any, revision, entries int) {
	s.t.Helper()
	taken := s.must(content, own)
	object, stored, _ := s.stored()
	if taken.New != step.isNew || taken.Revision != revision || taken.Evidence != object.Evidence {
		s.t.Errorf("%s: taken %+v", step.name, taken)
	}
	if found := len(s.Chain.Entries("w.ingest")); found != entries {
		s.t.Errorf("%s: %d entries instead of %d", step.name, found, entries)
	}
	if stored.Content != wire.SHA256([]byte(content)) || stored.Number != revision {
		s.t.Errorf("%s: revision %+v", step.name, stored)
	}
}

func TestARepeatedDeliveryGetsTheFirstAnswer(t *testing.T) {
	stage := start(t, wish{})
	first, again := stage.delivery("Trips are free.", nil), stage.delivery("Trips are free.", nil)
	other := stage.delivery("Trips are booked early.", nil)
	again.Header, other.Header = first.Header, first.Header
	var before, after ingest.Taken
	if status, refused := stage.call(connector, "ingestItem", first, &before); status != http.StatusCreated {
		t.Fatalf("%d, %+v", status, refused)
	}
	// The boundary between the parts of the body is another one, the delivery is the same.
	status, _ := stage.call(connector, "ingestItem", again, &after)
	if status != http.StatusCreated || before != after {
		t.Errorf("the repeat is answered with %d, %+v", status, after)
	}
	_, refused := stage.call(connector, "ingestItem", other, nil)
	if refused == nil || refused.Code != "k09.conflict.idempotency" {
		t.Errorf("the key stands for two deliveries: %+v", refused)
	}
	if object, _, _ := stage.stored(); object.Revision != 1 {
		t.Errorf("object %+v", object)
	}
}

func TestOnlyItsOwnConnectorDelivers(t *testing.T) {
	stage := start(t, wish{})
	_, refused := stage.call("k09-connector-mail", "ingestItem", stage.delivery("Trips are free.", nil), nil)
	if refused == nil || refused.Code != "k09.forbidden.source" || refused.Evidence == nil {
		t.Errorf("another connector is answered with %+v", refused)
	}
	stage.refuses("Trips are free.", map[string]any{"source": wire.NewID()}, "invalid.not_found")
	stage.source.Stopped = true
	stage.save()
	stage.refuses("Trips are free.", nil, "conflict.source_state")
	if object, _, _ := stage.stored(); object != nil {
		t.Errorf("object %+v", object)
	}
}

func TestWhatK09DoesNotTake(t *testing.T) {
	stage := start(t, wish{settings: map[string]string{"ITEM_MB": "1", "BACKLOG": "1"}})
	const text = "Trips are free."
	stage.refuses(text, map[string]any{"sensitivity_label": "Secret plans"}, "invalid.label")
	stage.refuses(text, map[string]any{"content_hash": wire.SHA256([]byte("other"))}, "invalid.request")
	stage.refuses(text, map[string]any{"rights": map[string]any{"mode": knowledge.Mapped}}, "invalid.request")
	stage.refuses(strings.Repeat("x", 3<<20), nil, "invalid.request")
	stage.must(text, nil)
	// One item waits for its derivation, and more is not allowed here. Changed rights still arrive.
	stage.refuses(text, map[string]any{"external_id": "another"}, "unavailable.overloaded")
	if taken := stage.must(text, map[string]any{"rights": rights(nil, "u-1")}); taken.Rights != 2 {
		t.Errorf("taken %+v", taken)
	}
	for class, code := range map[string]string{"personal-special": "invalid.data_class", "gone": "invalid.source"} {
		stage.source.DataClassDefault = class
		stage.save()
		stage.refuses(text, nil, code)
	}
}

func TestDeliveriesOfOneItemFollowEachOther(t *testing.T) {
	stage := start(t, wish{})
	texts, codes := []string{"one", "two", "three"}, make(chan string, 3)
	for _, text := range texts {
		input := stage.delivery(text, nil)
		go func() {
			_, refused := stage.call(connector, "ingestItem", input, nil)
			if refused != nil {
				codes <- refused.Code
				return
			}
			codes <- ""
		}()
	}
	for range texts {
		if code := <-codes; code != "" {
			t.Errorf("a delivery is answered with %s", code)
		}
	}
	object, _, _ := stage.stored()
	if object.Revision != 3 || len(stage.Chain.Entries("w.ingest")) != 3 {
		t.Errorf("object %+v with %d entries", object, len(stage.Chain.Entries("w.ingest")))
	}
}
