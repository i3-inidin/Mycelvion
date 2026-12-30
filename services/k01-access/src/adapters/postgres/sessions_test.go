package postgres_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// begin keeps a session that opens with "the value".
func begin(t *testing.T) (*postgres.Sessions, *store.Store, *session.Session) {
	t.Helper()
	database, box := open(t)
	sessions := postgres.NewSessions(database, box)
	begun := &session.Session{
		ID: wire.NewID(), Person: "p-01h2xcejqtf2nbrexx3vqjhp41", Areas: []wire.Area{"default", "works"},
		Area: "default", SignedIn: time.Now(), Ends: time.Now().Add(time.Hour), Run: wire.NewID(),
	}
	if err := sessions.Add(servicetest.Run(t), "the value", begun, "the id_token"); err != nil {
		t.Fatal(err)
	}
	return sessions, database, begun
}

func TestASessionStaysAsItHasBegun(t *testing.T) {
	sessions, _, begun := begin(t)
	ctx := servicetest.Run(t)
	if err := sessions.Move(ctx, "the value", "works"); err != nil {
		t.Fatal(err)
	}
	found, err := sessions.Use(ctx, "the value")
	if err != nil || found == nil {
		t.Fatalf("the session is %+v, %v", found, err)
	}
	if found.ID != begun.ID || found.Person != begun.Person || found.Run != begun.Run || found.Area != "works" ||
		!slices.Equal(found.Areas, begun.Areas) || found.Used.IsZero() {
		t.Errorf("the session is %+v", found)
	}
	if other, err := sessions.Use(ctx, "another value"); other != nil || err != nil {
		t.Errorf("another value opens %+v, %v", other, err)
	}
}

func TestASessionHasItsIdentityUntilItIsGone(t *testing.T) {
	sessions, _, _ := begin(t)
	ctx := servicetest.Run(t)
	if identity, err := sessions.Identity(ctx, "the value"); identity != "the id_token" || err != nil {
		t.Errorf("the id_token is %q, %v", identity, err)
	}
	if err := sessions.Remove(ctx, "the value"); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Identity(ctx, "the value"); !errors.Is(err, session.ErrOver) {
		t.Errorf("the session is still there: %v", err)
	}
}

func TestASessionEndsByItself(t *testing.T) {
	sessions, database, _ := begin(t)
	ctx := servicetest.Run(t)
	for name, statement := range map[string]string{
		"unused": "UPDATE session SET used = now() - interval '30 minutes', ends = now() + interval '1 hour'",
		"old":    "UPDATE session SET used = now(), ends = now()",
	} {
		err := database.Write(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if found, err := sessions.Use(ctx, "the value"); found != nil || err != nil {
			t.Errorf("%s: the session is %+v, %v", name, found, err)
		}
	}
}

func TestTheDatabaseCannotOpenASession(t *testing.T) {
	_, database, begun := begin(t)
	ctx := servicetest.Run(t)
	var value, identity []byte
	err := database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT value_hash, identity FROM session WHERE id = $1", string(begun.ID)).
			Scan(&value, &identity)
	})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(value, []byte("the value")) || bytes.Contains(identity, []byte("id_token")) {
		t.Errorf("the database has %q and %q", value, identity)
	}
}
