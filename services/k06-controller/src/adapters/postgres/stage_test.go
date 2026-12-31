// The stage of these tests: sessions in a real database, a clock that the test sets, a box that turns
// texts around, and a journal that keeps what others would hear.

package postgres_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	anna    wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	clerk   wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp51"
	ticket                 = "a ticket that only the sandbox has"
	request                = "Please write to Ben."
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a database with everything around it.
type stage struct {
	*postgres.Sessions

	t        *testing.T
	database *store.Store

	mu    sync.Mutex
	clock time.Time
	heard []session.Fact
	// broken lets the journal fail.
	broken error
}

// open returns sessions in an empty database, on a morning in March.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	made := &stage{
		t: t, database: storetest.Open(t, servicetest.New(t), steps),
		clock: time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC),
	}
	made.Sessions = postgres.NewSessions(made.database, made, made)
	made.Now = made.now
	return made
}

func (s *stage) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

// turned returns a text with its bytes turned around.
func turned(text []byte) []byte {
	made := slices.Clone(text)
	slices.Reverse(made)
	return made
}

// Seal implements postgres.Box.
func (s *stage) Seal(_ context.Context, value []byte, place string) (keys.Sealed, error) {
	return keys.Sealed{Key: "k06.data/test@1", Wrapped: []byte(place), Data: turned(value)}, nil
}

// Open implements postgres.Box.
func (s *stage) Open(_ context.Context, sealed keys.Sealed, place string) ([]byte, error) {
	if string(sealed.Wrapped) != place {
		return nil, errors.New("sealed for another place")
	}
	return turned(sealed.Data), nil
}

// Tell implements postgres.Journal.
func (s *stage) Tell(_ context.Context, _ pgx.Tx, _ *session.Session, fact session.Fact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken != nil {
		return s.broken
	}
	s.heard = append(s.heard, fact)
	return nil
}

// order is a start as a person asks for it, changed as the test wants it.
func (s *stage) order(key string, changes ...func(*session.Start)) session.Start {
	s.t.Helper()
	text := session.NewText(request)
	made, err := session.New(session.Basis{
		ID: wire.NewID(), Run: wire.NewID(), Mode: session.Interactive, Area: "sales", Purpose: "act-on-behalf",
		Starter: session.Starter{Component: "k01", Person: anna}, Person: anna, Agent: clerk,
		Input:      session.Input{Text: text.ID, Voice: session.OfPerson},
		Deployment: wire.NewID(), Delegation: wire.NewID(), Definition: wire.SHA256([]byte("{}")),
		Mandate: session.Mandate{Kind: session.UserRequest},
		Scopes:  []string{"read:knowledge"}, Classes: []string{"internal"}, Profile: []marks.Mark{marks.Sensitive},
		Limits: session.Limits{
			Steps: 10, Cost: 1_000_000, Work: wire.Duration(30 * time.Minute),
			Wait: wire.Duration(24 * time.Hour), Silence: wire.Duration(30 * time.Second),
		},
	}, marks.Set{}, s.now())
	if err != nil {
		s.t.Fatal(err)
	}
	made.Room = session.Room{Place: "place", Isolation: "gvisor", Ticket: wire.SHA256([]byte(ticket))}
	start := session.Start{
		Session: made, Order: session.Order{Key: key, Hash: wire.SHA256([]byte(key))},
		Definition: []byte("{}"), Texts: []session.Text{text},
	}
	for _, change := range changes {
		change(&start)
	}
	return start
}

// starts keeps a new session.
func (s *stage) starts(changes ...func(*session.Start)) *session.Session {
	s.t.Helper()
	made, isNew, err := s.Start(s.t.Context(), s.order(string(wire.NewID()), changes...))
	if err != nil || !isNew {
		s.t.Fatalf("%v, new: %v", err, isNew)
	}
	return made
}

// begins keeps a session whose agent program works with a key.
func (s *stage) begins(thumbprint string) *session.Session {
	s.t.Helper()
	return s.changes(s.starts().ID, func(changed *session.Session) error {
		now := s.now()
		right := session.Right{
			Runtime: wire.NewID(), Grant: wire.NewID(), Run: wire.NewID(), Ends: now.Add(time.Hour),
		}
		return errors.Join(
			changed.Open(ticket, session.Key{Public: "public", Thumbprint: thumbprint}, now),
			changed.Allow(right, now), changed.Work(now))
	})
}

// changes changes a session.
func (s *stage) changes(id wire.ID, change func(*session.Session) error, texts ...session.Text) *session.Session {
	s.t.Helper()
	changed, err := s.Change(s.t.Context(), id, change, texts...)
	if err != nil {
		s.t.Fatal(err)
	}
	return changed
}

// count returns the number that a statement finds.
func (s *stage) count(statement string, arguments ...any) int {
	s.t.Helper()
	var found int
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}
