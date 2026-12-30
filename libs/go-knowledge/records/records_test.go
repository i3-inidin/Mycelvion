// Tests of the metadata with a real PostgreSQL server: transactions, repeated requests, sources, spaces
// and reports of connectors.

package records_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const area = wire.Area("sales")

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// database returns empty metadata.
func database(t *testing.T) *records.Database {
	t.Helper()
	steps, err := records.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	return records.New(storetest.Open(t, servicetest.New(t), steps), servicetest.Catalogue(t, "k09"))
}

// proof returns the reference of an entry in the evidence chain.
func proof(sequence uint64) wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: sequence, Hash: wire.SHA256([]byte("entry"))}
}

// source returns a mapped source with every member set.
func source(name string) knowledge.Source {
	return knowledge.Source{
		ID: wire.NewID(), Area: area, Name: name, Standard: "git", Connector: "k09-connector-" + name,
		IDM: "main", Mode: knowledge.Mapped, ConfigRef: "sources/" + name, MappingVersion: 1, Evidence: proof(1),
		Settings: knowledge.Settings{
			Live: true, Mapping: map[string][]string{"*": {"staff"}, "hr": {}}, OrganisationGroup: "all",
			Labels: "microsoft-purview", DataClassDefault: "internal", Writers: knowledge.Curated,
			MaxRightsAge: wire.Duration(time.Hour),
		},
	}
}

func TestASourceComesBackAsItWasSaved(t *testing.T) {
	database, ctx := database(t), t.Context()
	space := knowledge.Space{
		ID: "handbook", Area: area, Name: "Handbook", DataClass: "internal", Writers: []string{"editors"},
		Readers: []string{}, Evidence: proof(2),
	}
	if err := database.SaveSpace(ctx, space); err != nil {
		t.Fatal(err)
	}
	if found, err := database.Space(ctx, area, "handbook"); err != nil || !reflect.DeepEqual(*found, space) {
		t.Errorf("space %+v, %v", found, err)
	}
	saved := source("wiki")
	if err := database.SaveSource(ctx, saved); err != nil {
		t.Fatal(err)
	}
	saved.Space, saved.Stopped, saved.MappingVersion, saved.Evidence = "handbook", true, 2, proof(3)
	saved.Mapping = map[string][]string{"hr": {"hr-staff"}}
	if err := database.SaveSource(ctx, saved); err != nil {
		t.Fatal(err)
	}
	for name, find := range map[string]func() (*knowledge.Source, error){
		"id":        func() (*knowledge.Source, error) { return database.Source(ctx, saved.ID) },
		"name":      func() (*knowledge.Source, error) { return database.SourceNamed(ctx, area, "wiki") },
		"connector": func() (*knowledge.Source, error) { return database.SourceOf(ctx, "k09-connector-wiki") },
	} {
		found, err := find()
		if err != nil || found == nil || time.Since(found.Changed) > time.Minute {
			t.Fatalf("by %s: %+v, %v", name, found, err)
		}
		if found.Changed = saved.Changed; !reflect.DeepEqual(*found, saved) {
			t.Errorf("by %s: %+v", name, found)
		}
	}
	if found, err := database.SourceNamed(ctx, "other", "wiki"); err != nil || found != nil {
		t.Errorf("in another area: %+v, %v", found, err)
	}
	if found, err := database.Sources(ctx, "other"); err != nil || len(found) != 0 {
		t.Errorf("sources of another area: %+v, %v", found, err)
	}
}

func TestTheDatabaseRefusesWhatCannotBe(t *testing.T) {
	database, ctx := database(t), t.Context()
	if err := database.SaveSource(ctx, source("wiki")); err != nil {
		t.Fatal(err)
	}
	other := source("wiki")
	other.Connector = "k09-connector-other"
	if err := database.SaveSource(ctx, other); !store.Repeats(err, "source_name") {
		t.Errorf("a second source with the name: %v", err)
	}
	other = source("files")
	other.Connector = "k09-connector-wiki"
	if err := database.SaveSource(ctx, other); !store.Repeats(err, "source_connector") {
		t.Errorf("a second source of the connector: %v", err)
	}
	other = source("files")
	other.Space = "nowhere"
	if err := database.SaveSource(ctx, other); err == nil {
		t.Error("a source in an unknown space is saved")
	}
}

func TestReportsOfConnectors(t *testing.T) {
	database, ctx := database(t), t.Context()
	wiki, files := source("wiki"), source("files")
	for _, each := range []knowledge.Source{wiki, files} {
		if err := database.SaveSource(ctx, each); err != nil {
			t.Fatal(err)
		}
	}
	if sync, err := database.Sync(ctx, wiki.ID); err != nil || !sync.Reported.IsZero() {
		t.Errorf("before the first report: %+v, %v", sync, err)
	}
	report := knowledge.Sync{
		DeltaToken: "17", LastFullSync: wire.Now(), LeftOut: 3, OpenContainers: []string{"guests"},
		Subscriptions: []knowledge.Subscription{{ID: "s1", Expires: wire.Now()}},
	}
	if err := database.SaveSync(ctx, wiki.ID, report); err != nil {
		t.Fatal(err)
	}
	found, err := database.Syncs(ctx, area)
	if err != nil || len(found) != 1 || found[wiki.ID].Reported.IsZero() {
		t.Fatalf("reports %+v, %v", found, err)
	}
	report.Reported = found[wiki.ID].Reported
	if !reflect.DeepEqual(found[wiki.ID], report) {
		t.Errorf("report %+v, saved %+v", found[wiki.ID], report)
	}
}

func TestAChangeIsCompleteOrNotThere(t *testing.T) {
	database, ctx := database(t), t.Context()
	failure := errors.New("no")
	err := database.Write(ctx, func(ctx context.Context) error {
		if err := database.SaveSource(ctx, source("wiki")); err != nil {
			return err
		}
		if found, err := database.SourceNamed(ctx, area, "wiki"); err != nil || found == nil {
			t.Errorf("the change does not see itself: %+v, %v", found, err)
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Errorf("the change ends with %v", err)
	}
	if found, err := database.SourceNamed(ctx, area, "wiki"); err != nil || found != nil {
		t.Errorf("a part of the change stays: %+v, %v", found, err)
	}
}

func TestARepeatedRequestChangesNothing(t *testing.T) {
	database, ctx := database(t), t.Context()
	provided := contract.MustLoad([]byte(`{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["k01"],
 "operations": [{"id": "order", "method": "POST", "path": "/v1/orders", "security": [["mtls"]], "parameters": [],
  "request": null, "responses": {"201": {}}}]}`))
	operation, _ := provided.Operation("order")
	request := &server.Request{
		Operation: operation, Header: http.Header{"Idempotency-Key": {"1"}}, Call: callctx.Call{Caller: "k01"},
	}
	done := 0
	for range 2 {
		answer, err := database.Once(ctx, request, func(ctx context.Context) (*server.Answer, error) {
			done++
			return server.Empty(http.StatusCreated), database.SaveSource(ctx, source("wiki"))
		})
		if err != nil || answer.Status != http.StatusCreated {
			t.Errorf("answer %+v, %v", answer, err)
		}
	}
	if done != 1 {
		t.Errorf("done %d times", done)
	}
}
