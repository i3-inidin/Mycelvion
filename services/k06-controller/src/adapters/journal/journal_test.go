// Tests of the entries about sessions, with a real database and a stand-in for the evidence chain.

package journal

import (
	"encoding/json/v2"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a journal with everything around it.
type stage struct {
	*Journal

	t        *testing.T
	kernel   *trusttest.Kernel
	database *store.Store
}

// open returns a journal over an empty database.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	kernel := trusttest.New(t)
	database := storetest.Open(t, kernel.Installation, steps)
	calls := kernel.Client("k06", evidence.Provider(kernel.Chain.Address), nil)
	chain := evidence.NewWriter("k06", calls, servicetest.Catalogue(t, "k06"))
	return &stage{New(database, chain, slog.New(slog.DiscardHandler)), t, kernel, database}
}

// tested returns a session of mode test that has read something sensitive.
func tested() *session.Session {
	return &session.Session{
		Basis: session.Basis{
			ID: wire.NewID(), Run: wire.NewID(), Mode: session.Test, Trace: callctx.NewCall(cases.Purpose).Trace,
			Case: &session.Case{Name: "first", Repetition: 1},
		},
		Room: session.Room{Isolation: "pretended"}, Marks: marks.Set{Sensitive: true}, Steps: 3,
	}
}

// tells tells a fact in a transaction of its own.
func (s *stage) tells(changed *session.Session, fact session.Fact) error {
	s.t.Helper()
	return s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		return s.Tell(s.t.Context(), tx, changed, fact)
	})
}

// sent empties the outbox and returns what the evidence chain has.
func (s *stage) sent() []trusttest.Entry {
	s.t.Helper()
	if err := s.relay.Flush(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
	return s.kernel.Chain.Entries(about)
}

// read returns the fields of an entry.
func read(t *testing.T, entry trusttest.Entry) fields {
	t.Helper()
	var found fields
	if err := json.Unmarshal(entry.Fields, &found, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheBeginningIsThereOnce(t *testing.T) {
	stage, test := open(t), tested()
	ctx, cancel := callctx.With(t.Context(), callctx.Call{
		Purpose: cases.Purpose, Run: test.Run, Trace: test.Trace, Deadline: time.Now().Add(time.Minute),
	})
	defer cancel()
	for range 2 {
		if err := stage.Started(ctx, test); err != nil {
			t.Fatal(err)
		}
	}
	if err := stage.tells(test, session.Fact{Change: session.Began}); err != nil {
		t.Error(err)
	}
	entries := stage.sent()
	if len(entries) != 1 || entries[0].Run != test.Run {
		t.Fatalf("%+v", entries)
	}
	want := fields{
		Session: test.ID, Mode: session.Test, Change: session.Began, Isolation: "pretended",
		Flags: "ui=0; sd=1; ee=0",
	}
	if found := read(t, entries[0]); found != want {
		t.Errorf("%+v", found)
	}
}

// The hash of an answer is there before anybody can read it, so it does not wait.
func TestAnAnswerIsThereAtOnce(t *testing.T) {
	stage, test, answer := open(t), tested(), wire.SHA256([]byte("Done."))
	ctx, cancel := callctx.With(t.Context(), callctx.Call{
		Purpose: cases.Purpose, Run: test.Run, Trace: test.Trace, Deadline: time.Now().Add(time.Minute),
	})
	defer cancel()
	for range 2 {
		if err := stage.Answered(ctx, test, answer); err != nil {
			t.Fatal(err)
		}
	}
	entries := stage.kernel.Chain.Entries(about)
	if len(entries) != 1 {
		t.Fatalf("%+v", entries)
	}
	want := fields{
		Session: test.ID, Mode: session.Test, Change: session.Answered, Flags: "ui=0; sd=1; ee=0", Answer: answer,
	}
	if found := read(t, entries[0]); found != want {
		t.Errorf("%+v", found)
	}
	stage.kernel.Chain.Fail("halted.provider")
	if err := stage.Answered(ctx, tested(), answer); err == nil {
		t.Error("an answer without its entry")
	}
}

func TestWhatHappensWaitsInTheOutbox(t *testing.T) {
	stage, test := open(t), tested()
	stage.kernel.Chain.Fail("halted.provider")
	if err := stage.tells(test, session.Fact{Change: session.Held, Refused: marks.External}); err != nil {
		t.Fatal(err)
	}
	test.EndReason = session.Failed
	if err := stage.tells(test, session.Fact{Change: session.Over}); err != nil {
		t.Fatal(err)
	}
	if err := stage.relay.Flush(t.Context()); err == nil {
		t.Error("a chain that is away has taken the entries")
	}
	stage.kernel.Chain.Fail("")
	entries := stage.sent()
	if len(entries) != 2 {
		t.Fatalf("%+v", entries)
	}
	if held := read(t, entries[0]); held.Change != session.Held || held.Refused != marks.External {
		t.Errorf("%+v", held)
	}
	over := read(t, entries[1])
	if over.Change != session.Over || over.EndReason != session.Failed || over.Steps == nil || *over.Steps != 3 {
		t.Errorf("%+v", over)
	}
	if entries[1].Run != test.Run || entries[1].Purpose != cases.Purpose {
		t.Errorf("run %s for %s", entries[1].Run, entries[1].Purpose)
	}
}

// What the evidence chain would never take must not wait there for ever.
func TestAnEntryThatNobodyTakesUndoesTheChange(t *testing.T) {
	stage, test := open(t), tested()
	test.EndReason = "tired"
	if err := stage.tells(test, session.Fact{Change: session.Over}); err == nil {
		t.Error("a reason that the type does not have")
	}
	person := tested()
	person.Mode = session.Interactive
	if err := stage.tells(person, session.Fact{Change: session.Over}); err == nil {
		t.Error("the end of a session whose events nobody would hear")
	}
	if entries := stage.sent(); len(entries) != 0 {
		t.Errorf("%+v", entries)
	}
}
