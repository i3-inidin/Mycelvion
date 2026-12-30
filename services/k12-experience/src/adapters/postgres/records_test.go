package postgres_test

import (
	"bytes"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// noon is when everything in these tests happens.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// stage is the store with its database.
type stage struct {
	*postgres.Store

	t        *testing.T
	database *store.Store
}

// open returns a store in an empty database, with a hash key for the area sales in 2026.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	database := storetest.Open(t, servicetest.New(t), steps)
	made := &stage{postgres.New(database), t, database}
	if _, err := made.AddHashKey(t.Context(), people.During("sales", noon), sealed("key")); err != nil {
		t.Fatal(err)
	}
	return made
}

// sealed is a sealed value.
func sealed(text string) keys.Sealed {
	return keys.Sealed{Key: "k12.data/test@1", Wrapped: []byte("wrapped"), Data: []byte(text)}
}

// entry is a place in the evidence chain.
func entry(number uint64) wire.EvidenceRef {
	return wire.EvidenceRef{Sequence: number, Hash: wire.SHA256(strconv.AppendUint(nil, number, 10))}
}

// record is what K05 has seen of a run of a person in the area sales.
func record(person, request string) runs.Kept {
	return runs.Kept{
		Record: runs.Record{Run: wire.NewID(), Task: "answer", Parts: []runs.Part{
			{Origin: runs.ContentRead, Kind: "passage", Object: wire.NewID(), Source: "graph"},
			{Origin: runs.AgentAction, Kind: "outcome", Code: "answered"},
		}},
		Sent: runs.Sent{Request: request, Content: []byte(request), Evidence: entry(1)},
		ID:   wire.NewID(), Recorded: noon, Sender: "k05", Period: people.During("sales", noon),
		Principal: people.Hash(person), Personal: true,
	}
}

// add keeps a record and expects that it is new, or that it is not.
func (s *stage) add(kept runs.Kept, wanted bool) {
	s.t.Helper()
	pseudonym := sealed("pseudonym")
	if added, err := s.Add(s.t.Context(), kept, &pseudonym); err != nil || added != wanted {
		s.t.Fatalf("added %v: %v", added, err)
	}
}

// text reads one value as a text; a missing one is empty.
func (s *stage) text(statement string, arguments ...any) (found string) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

func TestAPeriodHasOneKey(t *testing.T) {
	made, ctx := open(t), t.Context()
	period := people.During("sales", noon)
	counts, err := made.AddHashKey(ctx, period, sealed("another"))
	if err != nil || string(counts.Data) != "key" {
		t.Errorf("a second key counts: %q, %v", counts.Data, err)
	}
	if found, known, err := made.HashKey(ctx, period); err != nil || !known || string(found.Data) != "key" {
		t.Errorf("found %q, %v, %v", found.Data, known, err)
	}
	if _, known, err := made.HashKey(ctx, people.Period{Area: "sales", Year: 2027}); err != nil || known {
		t.Errorf("another year has a key: %v", err)
	}
}

func TestARecordIsKeptOnce(t *testing.T) {
	made, ctx := open(t), t.Context()
	first := record("anna", "one")
	if known, err := made.Knows(ctx, first.Period, first.Principal); err != nil || known {
		t.Errorf("known before the first record: %v, %v", known, err)
	}
	made.add(first, true)
	if known, err := made.Knows(ctx, first.Period, first.Principal); err != nil || !known {
		t.Errorf("not known after the first record: %v, %v", known, err)
	}
	made.add(record("ben", "one"), false)
	kept, found, err := made.Sent(ctx, "k05", "one")
	if err != nil || !found || kept.Evidence != first.Evidence || kept.Period != first.Period ||
		!bytes.Equal(kept.Content, first.Content) {
		t.Errorf("kept %+v, %v, %v", kept, found, err)
	}
	if _, found, err := made.Sent(ctx, "k09", "one"); err != nil || found {
		t.Errorf("another component finds it: %v", err)
	}
	if number := made.text("SELECT count(*)::text FROM record"); number != "1" {
		t.Errorf("%s records", number)
	}
	columns := made.text("SELECT concat_ws(' ', ending, sources::text, objects::text, outcome) FROM record")
	if columns != "answered {graph} {"+string(first.Objects()[0])+"} unknown" {
		t.Errorf("what the reports and the deletions need: %s", columns)
	}
}

func TestARunIsKnownToItsSenderInItsArea(t *testing.T) {
	made, ctx := open(t), t.Context()
	kept := record("anna", "one")
	made.add(kept, true)
	found, known, err := made.Of(ctx, kept.Run, "k05", "sales")
	if err != nil || !known || found.ID != kept.ID || found.Period != kept.Period ||
		!bytes.Equal(found.Principal, kept.Principal) {
		t.Errorf("found %+v, %v, %v", found, known, err)
	}
	if _, known, err := made.Of(ctx, kept.Run, "k05", "legal"); err != nil || known {
		t.Errorf("the run is known in another area: %v", err)
	}
	if _, known, err := made.Of(ctx, kept.Run, "k06", "sales"); err != nil || known {
		t.Errorf("the run is known to another component: %v", err)
	}
}

// rate adds a feedback to a record and tells whether it was new.
func (s *stage) rate(record wire.ID, request, class string, number uint64) bool {
	s.t.Helper()
	words := sealed("words of " + request)
	added, err := s.Rate(s.t.Context(), record, runs.Rating{
		Sent:  runs.Sent{Request: request, Content: []byte(request), Evidence: entry(number)},
		Given: noon, Class: class, Correction: &words,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return added
}

func TestTheLatestFeedbackCounts(t *testing.T) {
	made := open(t)
	kept := record("anna", "one")
	made.add(kept, true)
	if !made.rate(kept.ID, "first", "wrong", 2) || !made.rate(kept.ID, "second", "helpful", 3) {
		t.Error("a feedback is lost")
	}
	if made.rate(kept.ID, "first", "wrong", 2) || made.rate(wire.NewID(), "third", "wrong", 4) {
		t.Error("a repeat counts, or a feedback about nothing")
	}
	rows := made.text(`SELECT string_agg(concat_ws(' ', class, latest, correction IS NOT NULL), ', ' ORDER BY request)
FROM feedback`)
	if rows != "wrong f f, helpful t t" {
		t.Errorf("feedback: %s", rows)
	}
	sent, known, err := made.Rated(t.Context(), kept.ID, "first")
	if err != nil || !known || sent.Evidence != entry(2) || string(sent.Content) != "first" {
		t.Errorf("the first feedback is %+v, %v, %v", sent, known, err)
	}
}
