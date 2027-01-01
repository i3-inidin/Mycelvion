// Tests of the replay with a real database: what only the evidence chain knows is carried out before
// anybody gets in.

package deletion_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// workload is the unit that starts, and that has written the proofs.
const workload = "k09-ingest"

// somewhere is the place of entries that the tests did not write.
var somewhere = wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("entry"))}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// restored is a database next to an evidence chain that can know more than it.
type restored struct {
	*trusttest.Kernel

	t        *testing.T
	database *records.Database
	writer   *evidence.Writer
	source   wire.ID

	mu sync.Mutex
	// told are the events, with the object that each is about.
	told []string
}

// open is a gate that lets everybody in.
type open struct{}

func (open) Check(callctx.Call) *problem.Problem { return nil }

// prepare returns a database with a source.
func prepare(t *testing.T) *restored {
	t.Helper()
	made := &restored{Kernel: trusttest.New(t), t: t, source: wire.NewID()}
	catalogue := servicetest.Catalogue(t, "k09")
	steps, err := records.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	made.database = records.New(storetest.Open(t, made.Installation, steps), catalogue)
	calls := made.Client(workload, evidence.Provider(made.Chain.Address), nil)
	made.writer = evidence.NewWriter(workload, calls, catalogue)
	err = made.database.SaveSource(t.Context(), knowledge.Source{
		ID: made.source, Area: "sales", Name: "files", Standard: "files", Connector: "k09-connector-files",
		IDM: "main", Mode: knowledge.Mapped, MappingVersion: 1, Evidence: somewhere,
	})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// Announce notes an event.
func (r *restored) Announce(_ context.Context, event string, data map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.told = append(r.told, fmt.Sprint(event, " ", data["object"]))
	return nil
}

// put keeps an item that its source confirmed at a time, and returns its object.
func (r *restored) put(confirmed time.Time) wire.ID {
	r.t.Helper()
	object := knowledge.Object{
		ID: wire.NewID(), Source: r.source, Area: "sales", Name: string(wire.NewID()), Revision: 1,
		Confirmed: confirmed, Evidence: somewhere,
	}
	revision := knowledge.Revision{
		Object: object.ID, Number: 1, Content: wire.SHA256([]byte("content")), MediaType: "text/plain",
		Modified: confirmed, Wrapped: []byte("wrapped"), Description: []byte("sealed"), Evidence: somewhere,
	}
	err := r.database.Write(r.t.Context(), func(ctx context.Context) error {
		return errors.Join(r.database.SaveObject(ctx, object), r.database.SaveRevision(ctx, revision))
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return object.ID
}

// prove writes the proof of a deletion, and returns the deletion as it was in effect with it. An erasure names
// the decision of K17.
func (r *restored) prove(number int64, object wire.ID, reason knowledge.Reason) knowledge.Deletion {
	r.t.Helper()
	fields := map[string]any{"original": object, "reason": reason, "deletion_sequence": number}
	if reason == knowledge.Erasure {
		fields["decision"] = somewhere.Form()
	}
	place, err := r.writer.Write(servicetest.Run(r.t), evidence.Entry{Type: "w.deletion", Fields: fields})
	if err != nil {
		r.t.Fatal(err)
	}
	return knowledge.Deletion{Sequence: number, Object: object, Reason: reason, Evidence: place}
}

// enter lets a deletion take effect, as either unit does.
func (r *restored) enter(made knowledge.Deletion) {
	r.t.Helper()
	made.Time = time.Now()
	if err := r.database.Delete(r.t.Context(), made); err != nil {
		r.t.Fatal(err)
	}
}

// run starts the unit and returns its gate.
func (r *restored) run() (gate server.Gate, stop func()) {
	r.t.Helper()
	reader := evidence.NewReader(r.Client(workload, evidence.Provider(r.Chain.Address), nil))
	stop, err := unittest.Run(r.t, r.Installation, workload, nil, func(_ context.Context, base *unit.Base) error {
		service := &deletion.Service{Records: r.database, Chain: r.writer, Journal: r}
		gate = deletion.Attach(base, open{}, reader, r.database, service)
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return gate, stop
}

// opens waits until a gate lets somebody in, and checks which deletions the log has then.
func (r *restored) opens(gate server.Gate, expected ...knowledge.Deletion) {
	r.t.Helper()
	knowledgetest.Await(r.t, "the end of the replay", func() bool { return gate.Check(callctx.Call{}) == nil })
	found, err := r.database.Deletions(r.t.Context(), 0, 10)
	if err != nil {
		r.t.Fatal(err)
	}
	for index := range found {
		if found[index].Time.IsZero() {
			r.t.Errorf("deletion without a time: %+v", found[index])
		}
		found[index].Time, found[index].Statements = time.Time{}, nil
	}
	if !reflect.DeepEqual(found, expected) {
		r.t.Errorf("the log has %+v instead of %+v", found, expected)
	}
}

func TestALostDeletionGetsItsNumberBack(t *testing.T) {
	around := prepare(t)
	known := around.prove(1, around.put(time.Now()), knowledge.DeletedInSource)
	// The object came after the backup, so the database does not know it.
	unknown := around.prove(2, wire.NewID(), knowledge.Erasure)
	gate, stop := around.run()
	around.opens(gate, known, unknown)
	if object, err := around.database.Item(t.Context(), known.Object); err != nil || object != nil {
		t.Errorf("the object is still there: %+v, %v", object, err)
	}
	stop()
	// The next start finds nothing to do.
	gate, _ = around.run()
	around.opens(gate, known, unknown)
	expected := []string{
		"k09.original.deleted " + string(known.Object), "k09.original.deleted " + string(unknown.Object),
	}
	if !slices.Equal(around.told, expected) {
		t.Errorf("told is %v", around.told)
	}
	if entries := around.Chain.Entries("w.deletion"); len(entries) != 2 {
		t.Errorf("%d deletions are proven", len(entries))
	}
}

// After a loss the chain goes on in a new epoch. The database is older than both deletions, and their numbers are
// its own, so the second one has got the number of the first.
func TestADeletionBeforeALossOfTheChainIsNotForgotten(t *testing.T) {
	around := prepare(t)
	first := around.prove(1, around.put(time.Now()), knowledge.Erasure)
	around.Chain.Lose(len(around.Chain.Entries("")))
	second := around.prove(1, around.put(time.Now()), knowledge.Erasure)
	gate, _ := around.run()
	knowledgetest.Await(t, "the end of the replay", func() bool { return gate.Check(callctx.Call{}) == nil })
	for _, each := range []knowledge.Deletion{first, second} {
		if object, err := around.database.Item(t.Context(), each.Object); err != nil || object != nil {
			t.Errorf("the object is still there: %+v, %v", object, err)
		}
	}
	found, err := around.database.Deletions(t.Context(), 0, 10)
	if err != nil || len(found) != 2 || found[0].Object != second.Object || found[1].Object != first.Object {
		t.Errorf("the log has %+v, %v", found, err)
	}
}

func TestALostErasureEndsTheStatementsOnItsObject(t *testing.T) {
	around := prepare(t)
	object := around.put(time.Now())
	made := knowledge.Statement{
		ID: wire.NewID(), Area: "sales", Space: "handbook", Status: knowledge.Reviewed, Author: "p-1",
		Text:    keys.Sealed{Key: "k09.data/main@1", Wrapped: []byte("wrapped"), Data: []byte("sealed")},
		Owners:  []wire.Pseudonym{"p-1"},
		Sources: []knowledge.Support{{Passage: wire.NewID(), Object: object, Revision: 1}},
		Hash:    wire.SHA256([]byte("text")), Created: time.Now(), Evidence: somewhere,
	}
	space := knowledge.Space{ID: "handbook", Area: "sales", Name: "Handbook", Evidence: somewhere}
	err := errors.Join(around.database.SaveSpace(t.Context(), space), around.database.SaveStatements(t.Context(), made))
	if err != nil {
		t.Fatal(err)
	}
	lost := around.prove(1, object, knowledge.Erasure)
	gate, _ := around.run()
	around.opens(gate, lost)
	found, err := around.database.Statements(t.Context(), []wire.ID{made.ID})
	if ended := found[made.ID]; err != nil || ended.Status != knowledge.Invalid || !ended.Erased() {
		t.Errorf("the statement is %+v, %v", ended, err)
	}
	expected := []string{
		"k09.original.deleted " + string(object), "k09.derivative.invalidated <nil>", "k09.statement.changed <nil>",
	}
	if entries := around.Chain.Entries("k09.statement"); len(entries) != 1 || !slices.Equal(around.told, expected) {
		t.Errorf("%d entries about statements, told is %v", len(entries), around.told)
	}
}

func TestAProofWithoutEffectLeadsToADeletion(t *testing.T) {
	around := prepare(t)
	soon := time.Now().Add(time.Hour)
	left, back := around.put(time.Now()), around.put(soon)
	// The unit ended before these could take effect, so another one got their number.
	around.prove(1, left, knowledge.Erasure)
	around.prove(1, back, knowledge.DeletedInSource)
	last := around.prove(1, around.put(soon), knowledge.Erasure)
	around.enter(last)
	gate, _ := around.run()
	knowledgetest.Await(t, "the end of the replay", func() bool { return gate.Check(callctx.Call{}) == nil })
	entries := around.Chain.Entries("w.deletion")
	if len(entries) != 4 {
		t.Fatalf("%d deletions are proven", len(entries))
	}
	log, err := around.database.Deletions(t.Context(), 0, 10)
	if err != nil || len(log) != 2 || log[1].Object != left || log[1].Sequence != 2 || log[1].Evidence.Sequence != 3 {
		t.Errorf("the log has %+v, %v", log, err)
	}
	if again := string(entries[3].Fields); !strings.Contains(again, `"decision":"`+somewhere.Form()) {
		t.Errorf("the new proof does not name the decision: %s", again)
	}
	// Its source has confirmed the other one since.
	if object, err := around.database.Item(t.Context(), back); err != nil || object == nil {
		t.Errorf("what the source still has is gone, %v", err)
	}
}

// A unit has brought a deletion back and broken off before it came to one that was only proven. The time of the
// first is later here than the overlap reaches back.
func TestAReplayThatBrokeOffGoesOnWhereItBegan(t *testing.T) {
	around := prepare(t)
	if _, err := around.database.BeginReplay(t.Context()); err != nil {
		t.Fatal(err)
	}
	left := around.prove(1, around.put(time.Now()), knowledge.Erasure).Object
	back := around.prove(1, wire.NewID(), knowledge.Erasure)
	back.Time = time.Now().Add(48 * time.Hour)
	if err := around.database.Delete(t.Context(), back); err != nil {
		t.Fatal(err)
	}
	gate, _ := around.run()
	knowledgetest.Await(t, "the end of the replay", func() bool { return gate.Check(callctx.Call{}) == nil })
	if object, err := around.database.Item(t.Context(), left); err != nil || object != nil {
		t.Errorf("the object is still there: %+v, %v", object, err)
	}
	if since, err := around.database.BeginReplay(t.Context()); err != nil || since.Year() < 2000 {
		t.Errorf("the next start begins at %s, %v", since, err)
	}
}

func TestAMissingNumberKeepsTheUnitClosed(t *testing.T) {
	around := prepare(t)
	first := knowledge.Deletion{Sequence: 1, Object: wire.NewID(), Reason: knowledge.Erasure, Evidence: somewhere}
	around.enter(first)
	third := around.prove(3, wire.NewID(), knowledge.DeletedInSource)
	gate, _ := around.run()
	knowledgetest.Await(t, "the own deletion", func() bool {
		last, err := around.database.Watermark(t.Context())
		return err == nil && last == 3
	})
	if gate.Check(callctx.Call{}) == nil {
		t.Error("the unit is open although a deletion is missing")
	}
	// The other unit starts later, with what it has proven.
	second := first
	second.Sequence, second.Object = 2, wire.NewID()
	around.enter(second)
	around.opens(gate, first, second, third)
}

// Nothing is deleted because another unit of K09 has said so, not even what the units themselves have proven, until
// people have looked at the entry.
func TestADeletionThatSomebodyElseHasProvenKeepsTheUnitClosed(t *testing.T) {
	around := prepare(t)
	kept, own := around.put(time.Now()), around.put(time.Now())
	around.prove(1, own, knowledge.Erasure)
	forged := around.Chain.Only(t, "w.deletion")
	forged.Source = "k09-connector-files"
	forged.Fields = fmt.Appendf(nil, `{"original":%q,"reason":"erasure","deletion_sequence":2}`, kept)
	around.Chain.Forge(t, forged)
	gate, stop := around.run()
	knowledgetest.Await(t, "the refusal because of the entry", func() bool {
		refused := gate.Check(callctx.Call{})
		return refused != nil && errors.Is(refused, evidence.ErrWriter)
	})
	stop()
	for _, object := range []wire.ID{kept, own} {
		if found, err := around.database.Item(t.Context(), object); err != nil || found == nil {
			t.Errorf("the object %s is gone, %v", object, err)
		}
	}
}
