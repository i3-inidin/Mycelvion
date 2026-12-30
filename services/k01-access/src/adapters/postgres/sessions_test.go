package postgres_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

func TestTheDatabaseCannotOpenASession(t *testing.T) {
	database, box := open(t)
	sessions, ctx := postgres.NewSessions(database, box), servicetest.Run(t)
	begun := &session.Session{
		ID: wire.NewID(), Person: "p-01h2xcejqtf2nbrexx3vqjhp41", Areas: []wire.Area{"default", "works"},
		Area: "works", SignedIn: time.Now(), Ends: time.Now().Add(time.Hour), Identity: "an id_token",
		Run: wire.NewID(),
	}
	if err := sessions.Add(ctx, "the value", begun); err != nil {
		t.Fatal(err)
	}
	var value, identity []byte
	find := func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT value_hash, identity FROM session WHERE id = $1 AND area = 'works'",
			string(begun.ID)).Scan(&value, &identity)
	}
	if err := database.Read(ctx, find); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(value, []byte("the value")) || bytes.Contains(identity, []byte("id_token")) {
		t.Errorf("the database has %q and %q", value, identity)
	}
	if err := sessions.Remove(ctx, "the value"); err != nil {
		t.Fatal(err)
	}
	if err := database.Read(ctx, find); err == nil {
		t.Error("the session is still there")
	}
}
