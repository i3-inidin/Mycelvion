package postgres_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// ends notes which sessions have ended, and how, or fails.
type ends struct {
	known   map[wire.ID]session.End
	failure error
}

// Announce implements postgres.Announcer.
func (e *ends) Announce(_ context.Context, _ pgx.Tx, over *session.Session, how session.End) error {
	if over.Run == "" || over.Ends.IsZero() {
		return errors.New("nobody knows to which run the end belongs")
	}
	e.known[over.ID] = how
	return e.failure
}

// begin keeps a session that opens with "the value".
func begin(t *testing.T, heard *ends) (*postgres.Sessions, *store.Store, *session.Session) {
	t.Helper()
	database, box := open(t)
	sessions, begun := beginIn(t, heard, database, box)
	return sessions, database, begun
}

// beginIn does so in a database.
func beginIn(
	t *testing.T, heard *ends, database *store.Store, box *keys.Box,
) (*postgres.Sessions, *session.Session) {
	t.Helper()
	heard.known = map[wire.ID]session.End{}
	sessions := postgres.NewSessions(database, box, heard)
	begun := &session.Session{
		ID: wire.NewID(), Person: anna, Areas: []wire.Area{"default", "works"},
		Area: "default", SignedIn: time.Now(), Ends: time.Now().Add(time.Hour), Run: wire.NewID(),
	}
	if err := sessions.Add(servicetest.Run(t), "the value", begun, "the id_token"); err != nil {
		t.Fatal(err)
	}
	return sessions, begun
}

func TestASessionStaysAsItHasBegun(t *testing.T) {
	sessions, _, begun := begin(t, &ends{})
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
	sessions, _, _ := begin(t, &ends{})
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
	for name, statement := range map[string]string{
		"unused": "UPDATE session SET used = now() - interval '30 minutes'",
		"old":    "UPDATE session SET ends = now()",
	} {
		heard := &ends{}
		sessions, database, begun := begin(t, heard)
		ctx := servicetest.Run(t)
		if err := sessions.Expire(ctx); err != nil || len(heard.known) != 0 {
			t.Errorf("%s: before its time, the ends are %v, %v", name, heard.known, err)
		}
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
		if err := sessions.Expire(ctx); err != nil || heard.known[begun.ID] != session.Expired {
			t.Errorf("%s: the ends are %v, %v", name, heard.known, err)
		}
	}
}

func TestNoSessionEndsUnheard(t *testing.T) {
	heard := &ends{failure: errors.New("the end cannot be announced")}
	sessions, _, begun := begin(t, heard)
	ctx := servicetest.Run(t)
	if err := sessions.End(ctx, begun.ID, session.Ended); !errors.Is(err, heard.failure) {
		t.Errorf("the end gives %v", err)
	}
	if found, err := sessions.Use(ctx, "the value"); found == nil || err != nil {
		t.Errorf("the session is %+v, %v", found, err)
	}
	heard.failure = nil
	if err := sessions.End(ctx, begun.ID, session.Ended); err != nil || heard.known[begun.ID] != session.Ended {
		t.Errorf("the ends are %v, %v", heard.known, err)
	}
	clear(heard.known)
	if err := sessions.End(ctx, begun.ID, session.Ended); err != nil || len(heard.known) != 0 {
		t.Errorf("the second end gives %v, %v", heard.known, err)
	}
}

func TestTheDatabaseCannotOpenASession(t *testing.T) {
	_, database, begun := begin(t, &ends{})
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
