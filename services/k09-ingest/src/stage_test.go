// The stage of the tests: the running unit with a real database and a real store for originals, and a
// simulated connector that delivers for a source. The trust kernel are stand-ins. The workers and their
// programs run only where a test needs them.

package main

import (
	"context"
	"encoding/json/v2"
	"maps"
	"net/http"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/choice"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

const (
	area      = wire.Area("sales")
	connector = "k09-connector-files"
	document  = "sites/7/Travel rules.docx"

	// clerk is known to K02 as u-1; nobody is u-9.
	clerk = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
)

func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t *testing.T
	// events are those that K12 gets, if a test wants any.
	events  *knowledgetest.Listener
	records *records.Database
	unit    *trusttest.Unit
	// settings are those of the unit.
	settings map[string]string
	// address is that of the unit, also when it is not ready.
	address string
	// models are the model gateway, if the unit does the work for the search.
	models *knowledgetest.Models
	// source is the one the connector delivers for.
	source knowledge.Source
}

// wish is what a test wants to have different.
type wish struct {
	// source changes the source before it is set up.
	source func(source *knowledge.Source)
	// settings are those of the unit.
	settings map[string]string
	// subjects are those of the events that K12 follows.
	subjects []string
	// derives lets the unit do the work for the search as well.
	derives bool
}

// start sets up a source and runs the unit.
func start(t *testing.T, wanted wish) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, source: knowledge.Source{
		ID: wire.NewID(), Area: area, Name: "files", Standard: "graph", Connector: connector, IDM: "main",
		Mode: knowledge.TakenOver, MappingVersion: 1,
		Settings: knowledge.Settings{Live: true, Labels: "microsoft-purview", Writers: knowledge.Organisation},
		Evidence: wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("the source"))},
	}}
	made.Issuer.Know("main", "u-1", clerk)
	if wanted.source != nil {
		wanted.source(&made.source)
	}
	settings := storetest.Settings(t, made.Installation)
	steps, err := records.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := storetest.OpenWith(t, made.Installation, settings, steps)
	if err != nil {
		t.Fatal(err)
	}
	made.records = records.New(opened, servicetest.Catalogue(t, "k09"))
	made.save()
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	if len(wanted.subjects) > 0 {
		made.events = knowledgetest.Listen(t, made.Installation, transport.Unit{
			Workload: "k09-ingest", Publishes: api.Events, Follows: choice.Subjects,
		}, wanted.subjects...)
		maps.Copy(settings, made.events.Settings)
	}
	maps.Copy(settings, knowledgetest.StartOriginals(t, made.Installation))
	settings["WORKERS"] = "0"
	if wanted.derives {
		settings["WORKERS"] = "2"
		maps.Copy(settings, knowledgetest.StartExtraction(t, made.Installation))
		maps.Copy(settings, knowledgetest.StartSearch(t, made.Installation))
		maps.Copy(settings, knowledgetest.StartVectors(t, made.Installation))
		made.models = knowledgetest.StartModels(t, made.Kernel)
		maps.Copy(settings, made.models.Settings)
	}
	maps.Copy(settings, wanted.settings)
	made.settings = settings
	made.unit = made.Start(component(), settings)
	made.address = made.unit.Address()
	return made
}

// save stores the source, as an administrator does through the other unit.
func (s *stage) save() {
	s.t.Helper()
	s.source.Evidence.Sequence++
	if err := s.records.SaveSource(s.t.Context(), s.source); err != nil {
		s.t.Fatal(err)
	}
}

// call calls an operation as a workload and returns the status, or the refusal.
func (s *stage) call(workload, operation string, input client.Input, answer any) (int, *problem.Problem) {
	s.t.Helper()
	provider := client.Provider{Workload: "k09-ingest", Address: s.address, Contract: api.Ingest}
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall("system.ingest"))
	defer cancel()
	output, err := s.Client(workload, provider, nil).Call(ctx, operation, input, answer)
	if err == nil {
		return output.Status, nil
	}
	received, answered := client.Received(err)
	if !answered {
		s.t.Fatalf("%s: %v", operation, err)
	}
	return received.Status, received
}

// delivery returns the request with which the connector delivers the document, with some metadata of its
// own.
func (s *stage) delivery(content string, own map[string]any) client.Input {
	s.t.Helper()
	metadata := map[string]any{
		"source": s.source.ID, "external_id": document, "container": "sites/7", "media_type": "text/plain",
		"title": "Travel rules", "link": "https://files.example.org/travel", "modified": "2026-12-01T10:00:00Z",
		"rights": map[string]any{"mode": s.source.Mode},
	}
	if s.source.Mode == knowledge.TakenOver {
		metadata["rights"] = rights([]string{"staff"}, "u-1", "u-9")
	}
	maps.Copy(metadata, own)
	text, err := json.Marshal(metadata)
	if err != nil {
		s.t.Fatal(err)
	}
	mediaType, body, err := contract.Join(map[string]contract.Part{
		"metadata": {MediaType: "application/json", Content: text},
		"content":  {MediaType: "application/octet-stream", Content: []byte(content)},
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return client.Input{
		Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Raw: body, MediaType: mediaType,
	}
}

// deliver delivers the document as its connector does.
func (s *stage) deliver(content string, own map[string]any) (ingest.Taken, *problem.Problem) {
	s.t.Helper()
	var taken ingest.Taken
	status, refused := s.call(connector, "ingestItem", s.delivery(content, own), &taken)
	taken.New = status == http.StatusCreated
	return taken, refused
}

// must delivers the document, which the unit has to take.
func (s *stage) must(content string, own map[string]any) ingest.Taken {
	s.t.Helper()
	taken, refused := s.deliver(content, own)
	if refused != nil {
		s.t.Fatalf("%s, %s", refused.Code, refused.Detail)
	}
	return taken
}

// refuses checks that the unit answers a delivery with a code.
func (s *stage) refuses(content string, own map[string]any, code string) {
	s.t.Helper()
	if _, refused := s.deliver(content, own); refused == nil || refused.Code != "k09."+code {
		s.t.Errorf("%v is answered with %+v instead of %s", own, refused, code)
	}
}

// stored returns what the metadata say about the document; the object is nil when it is not there.
func (s *stage) stored() (object *knowledge.Object, revision *knowledge.Revision, rights *knowledge.Rights) {
	s.t.Helper()
	err := s.records.Read(s.t.Context(), func(ctx context.Context) (err error) {
		if object, err = s.records.Object(ctx, s.source.ID, document); err != nil || object == nil {
			return err
		}
		if revision, err = s.records.Revision(ctx, object.ID, object.Revision); err != nil {
			return err
		}
		rights, err = s.records.Rights(ctx, object.ID, object.Rights)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return object, revision, rights
}

// rights are those a source names for groups and people.
func rights(groups []string, persons ...string) map[string]any {
	return map[string]any{"mode": knowledge.TakenOver, "groups": groups, "persons": persons}
}

// decode reads JSON that a stand-in got.
func decode[T any](t *testing.T, text []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(text, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
