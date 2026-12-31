// Sessions that end while somebody goes on with them.

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// blocked waits until a statement cannot go on because of another one.
func blocked(t *testing.T, database *store.Store) {
	t.Helper()
	ctx, waiting := servicetest.Run(t), 0
	for end := time.Now().Add(time.Minute); waiting == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Error("nothing waits for the other change")
			return
		}
		err := database.Read(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		})
		if err != nil {
			t.Error(err)
			return
		}
	}
}

// Another tab goes on with the session while a page that has found it over ends it.
func TestASessionGoesOnOrEndsButNeverBoth(t *testing.T) {
	heard := &ends{}
	sessions, database, begun := begin(t, heard)
	ctx := servicetest.Run(t)
	execute(t, database, "UPDATE session SET used = now() - interval '1 hour'")
	type answer struct {
		goesOn bool
		err    error
	}
	page := make(chan answer, 1)
	err := database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE session SET used = now()"); err != nil {
			return err
		}
		go func() {
			goesOn, err := sessions.CloseIfOver(ctx, "the value")
			page <- answer{goesOn, err}
		}()
		blocked(t, database)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := <-page; !got.goesOn || got.err != nil || len(heard.known) != 0 {
		t.Errorf("the token came first, but the page gets %+v, the ends are %v", got, heard.known)
	}
	see(t, sessions, "the value")

	execute(t, database, "UPDATE session SET used = now() - interval '1 hour'")
	late := make(chan error, 1)
	heard.meanwhile = func() {
		go func() { late <- sessions.Renew(ctx, "the value", time.Now(), 30*time.Minute) }()
		blocked(t, database)
	}
	if goesOn, err := sessions.CloseIfOver(ctx, "the value"); goesOn || err != nil ||
		heard.known[begun.ID] != session.Expired {
		t.Errorf("the page came first, but gets %t, %v, and the ends are %v", goesOn, err, heard.known)
	}
	if err := <-late; !errors.Is(err, session.ErrOver) {
		t.Errorf("the late token gives %v", err)
	}
	if goesOn, err := sessions.CloseIfOver(ctx, "the value"); goesOn || err != nil {
		t.Errorf("a session that is not there gives %t, %v", goesOn, err)
	}
}
