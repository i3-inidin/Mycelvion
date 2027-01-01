// Tests of an answer whose entry is there although the session could not be kept.

package journal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// errAway is the error of a database that has gone.
var errAway = errors.New("the database is away")

// glass is a box that hides nothing.
type glass struct{}

// Seal implements postgres.Box.
func (glass) Seal(_ context.Context, value []byte, place string) (keys.Sealed, error) {
	return keys.Sealed{Key: "k06.data/test@1", Wrapped: []byte(place), Data: value}, nil
}

// Open implements postgres.Box.
func (glass) Open(_ context.Context, sealed keys.Sealed, _ string) ([]byte, error) {
	return sealed.Data, nil
}

// shaky keeps sessions, but not when it breaks: then the next change fails.
type shaky struct {
	*postgres.Sessions

	breaks bool
}

// Change implements cases.Sessions.
func (s *shaky) Change(
	ctx context.Context, id wire.ID, change func(changed *session.Session) error, texts ...session.Text,
) (*session.Session, error) {
	if s.breaks {
		s.breaks = false
		return nil, errAway
	}
	return s.Sessions.Change(ctx, id, change, texts...)
}

// works keeps a test whose agent program is at work.
func (s *shaky) works(t *testing.T) *session.Session {
	t.Helper()
	const ticket = "a ticket"
	text, now := session.NewText("{}"), time.Now()
	basis := tested().Basis
	basis.Case.TestRun = wire.NewID()
	basis.Starter = session.Starter{Component: "k08"}
	basis.Input = session.Input{Text: text.ID, Voice: session.OfPerson}
	basis.Definition = wire.SHA256([]byte("{}"))
	basis.Limits = session.Limits{Steps: 1, Work: wire.Duration(time.Hour), Silence: wire.Duration(time.Minute)}
	made, err := session.New(basis, marks.Set{}, now)
	if err != nil {
		t.Fatal(err)
	}
	made.Room = session.Room{Place: "place", Isolation: "pretended", Ticket: wire.SHA256([]byte(ticket))}
	_, _, err = s.Start(t.Context(), session.Start{
		Session: made, Order: session.Order{Key: "first", Hash: basis.Definition},
		Definition: []byte("{}"), Texts: []session.Text{text},
	})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := s.Change(t.Context(), made.ID, func(changed *session.Session) error {
		key := session.Key{Public: "public", Thumbprint: "of the sandbox"}
		return errors.Join(changed.Open(ticket, key, now), changed.Work(now))
	})
	if err != nil {
		t.Fatal(err)
	}
	return opened
}

// The agent program hands in its answer again when it was not kept. That is another call with a run of its own.
func TestAnAnswerThatWasNotKeptCanComeAgain(t *testing.T) {
	stage := open(t)
	sessions := &shaky{Sessions: postgres.NewSessions(stage.database, glass{}, stage)}
	test := sessions.works(t)
	calls := &cases.Calls{Sessions: sessions, Proofs: stage, Now: time.Now}
	finish := func() error {
		ctx, cancel := callctx.With(t.Context(), callctx.NewCall(cases.Purpose))
		defer cancel()
		return calls.Finish(ctx, test.ID, cases.Ending{Answer: "Done."})
	}
	sessions.breaks = true
	if err := finish(); !errors.Is(err, errAway) {
		t.Fatalf("%v", err)
	}
	if entries := stage.kernel.Chain.Entries(about); len(entries) != 1 {
		t.Fatalf("before the repeat: %+v", entries)
	}
	if err := finish(); err != nil {
		t.Fatalf("the repeat: %v", err)
	}
	found, err := sessions.ByID(t.Context(), test.ID)
	if err != nil || found.EndReason != session.Done || found.Answer.Hash != wire.SHA256([]byte("Done.")) {
		t.Errorf("%+v, %v", found, err)
	}
	if entries := stage.kernel.Chain.Entries(about); len(entries) != 1 || entries[0].Run != test.Run {
		t.Errorf("%+v", entries)
	}
}
