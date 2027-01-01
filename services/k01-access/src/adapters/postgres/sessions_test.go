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
	// meanwhile happens before the end counts for others.
	meanwhile func()
}

// Announce implements postgres.Announcer.
func (e *ends) Announce(_ context.Context, _ pgx.Tx, over *session.Session, how session.End) error {
	if over.Run == "" || over.Ends.IsZero() {
		return errors.New("nobody knows to which run the end belongs")
	}
	e.known[over.ID] = how
	if e.meanwhile != nil {
		e.meanwhile()
	}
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
		Used: time.Now(), Idle: 30 * time.Minute, Connection: "partners",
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
	found, err := sessions.Find(ctx, "the value")
	if err != nil || found == nil {
		t.Fatalf("the session is %+v, %v", found, err)
	}
	if found.ID != begun.ID || found.Person != begun.Person || found.Run != begun.Run || found.Area != "works" ||
		!slices.Equal(found.Areas, begun.Areas) || found.Used.IsZero() || found.Connection != "partners" {
		t.Errorf("the session is %+v", found)
	}
	if other, err := sessions.Find(ctx, "another value"); other != nil || err != nil {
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

// A key is halted when somebody else may have it. What it has sealed counts no more then, while a K18 that is only
// away says nothing about a session.
func TestASessionEndsWithItsKey(t *testing.T) {
	database, kernel := installed(t)
	beginIn(t, &ends{}, database, boxOf(t, kernel))
	sessions, ctx := postgres.NewSessions(database, boxOf(t, kernel), &ends{}), servicetest.Run(t)
	kernel.Vault.Fail("halted.provider")
	if _, err := sessions.Identity(ctx, "the value"); err == nil || errors.Is(err, session.ErrOver) {
		t.Errorf("without K18: %v", err)
	}
	kernel.Vault.Fail("")
	kernel.Vault.HaltWrapping("k01.data")
	if _, err := sessions.Identity(ctx, "the value"); !errors.Is(err, session.ErrOver) {
		t.Errorf("with a halted key: %v", err)
	}
}

func TestASessionEndsByItself(t *testing.T) {
	for name, statement := range map[string]string{
		"30 minutes":  "UPDATE session SET used = now() - interval '30 minutes'",
		"5 minutes":   "UPDATE session SET used = now() - interval '5 minutes', idle_seconds = 300",
		"end of time": "UPDATE session SET ends = now()",
	} {
		heard := &ends{}
		sessions, database, begun := begin(t, heard)
		ctx := servicetest.Run(t)
		if err := sessions.Expire(ctx); err != nil || len(heard.known) != 0 {
			t.Errorf("%s: before its time, the ends are %v, %v", name, heard.known, err)
		}
		execute(t, database, statement)
		if found, err := sessions.Find(ctx, "the value"); found != nil || err != nil {
			t.Errorf("%s: the session is %+v, %v", name, found, err)
		}
		if err := sessions.Expire(ctx); err != nil || heard.known[begun.ID] != session.Expired {
			t.Errorf("%s: the ends are %v, %v", name, heard.known, err)
		}
	}
}

// execute runs a statement in the database of the unit.
func execute(t *testing.T, database *store.Store, statement string) {
	t.Helper()
	ctx := servicetest.Run(t)
	err := database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, statement)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// see returns a session that has to be there.
func see(t *testing.T, sessions *postgres.Sessions, value string) *session.Session {
	t.Helper()
	found, err := sessions.Find(servicetest.Run(t), value)
	if err != nil || found == nil {
		t.Fatalf("%s opens %+v, %v", value, found, err)
	}
	return found
}

// rested returns for how many minutes nobody has used a session.
func rested(found *session.Session) float64 {
	return found.Now.Sub(found.Used).Round(time.Minute).Minutes()
}

func TestOnlyATokenOfK02LetsASessionWaitAnew(t *testing.T) {
	sessions, database, _ := begin(t, &ends{})
	ctx := servicetest.Run(t)
	execute(t, database, "UPDATE session SET used = used - interval '10 minutes'")
	before, after := see(t, sessions, "the value"), see(t, sessions, "the value")
	if !after.Used.Equal(before.Used) || rested(after) != 10 || after.Idle != 30*time.Minute {
		t.Errorf("a look has changed %+v to %+v", before, after)
	}
	// The time counts from when K01 has asked, also when the answer took a while or another one came first.
	// Of two answers that overtake each other, both values come from the one for which K01 has asked last.
	for _, each := range []struct{ ago, idle time.Duration }{
		{time.Minute, 5 * time.Minute}, {2 * time.Minute, 20 * time.Minute},
	} {
		if err := sessions.Renew(ctx, "the value", time.Now().Add(-each.ago), each.idle); err != nil {
			t.Fatal(err)
		}
		if renewed := see(t, sessions, "the value"); rested(renewed) != 1 || renewed.Idle != 5*time.Minute {
			t.Errorf("after a token that came %s ago the session is %+v", each.ago, renewed)
		}
	}
}

func TestASessionWhoseTimeIsOverDoesNotComeBack(t *testing.T) {
	heard := &ends{}
	sessions, database, begun := begin(t, heard)
	ctx := servicetest.Run(t)
	execute(t, database, "UPDATE session SET used = now() - interval '1 hour'")
	for range 2 {
		if err := sessions.Close(ctx, "the value"); err != nil || heard.known[begun.ID] != session.Expired {
			t.Errorf("the ends are %v, %v", heard.known, err)
		}
	}
	if err := sessions.Renew(ctx, "the value", time.Now(), 5*time.Minute); !errors.Is(err, session.ErrOver) {
		t.Errorf("a late token gives %v", err)
	}
}

// The version before this one works beside it on the same database (K18 LLD 6.1). These are its statements.
func TestSessionsOfTheVersionBefore(t *testing.T) {
	sessions, database, _ := begin(t, &ends{})
	execute(t, database, `INSERT INTO session (value_hash, id, person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends)
SELECT sha256('of before'), 'of before', person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends FROM session`)
	if found := see(t, sessions, "of before"); found.Idle != 30*time.Minute || rested(found) != 0 ||
		found.Connection != "" {
		t.Errorf("a session that it has begun is %+v", found)
	}
	execute(t, database, "UPDATE session SET used = now() - interval '29 minutes'")
	execute(t, database, `UPDATE session SET used = now()
WHERE ends > now() AND used > now() - make_interval(secs => 1800)`)
	for _, value := range []string{"of before", "the value"} {
		if found := see(t, sessions, value); rested(found) != 0 {
			t.Errorf("a request there leaves %+v", found)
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
	if found, err := sessions.Find(ctx, "the value"); found == nil || err != nil {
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
