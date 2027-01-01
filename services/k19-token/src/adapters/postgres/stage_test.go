// The stage of the tests: a ledger over a real database, as two instances of the unit see it, and a
// clock that the test sets.

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

const signingKey = "k19.action-token/main@4"

// payment is what the tokens are for.
var payment = wire.SHA256([]byte("payment"))

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a ledger with everything around it.
type stage struct {
	t *testing.T
	// instances are two ledgers on the same database.
	instances [2]*postgres.Ledger
	database  *store.Store

	mu    sync.Mutex
	clock time.Time
	// broken lets the journal fail.
	broken error
	// chain is what is proven.
	chain epochs.Proven
}

// open returns the ledgers in an empty database.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	installation := servicetest.New(t)
	made := &stage{t: t, chain: epochs.Proven{Chain: 1}, clock: time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)}
	settings := storetest.Settings(t, installation)
	for index := range made.instances {
		if made.database, err = storetest.OpenWith(t, installation, settings, steps); err != nil {
			t.Fatal(err)
		}
		made.instances[index] = postgres.NewLedger(made.database, made)
		made.instances[index].Now = made.now
	}
	return made
}

// now returns the time of the stage.
func (s *stage) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

// wait lets time pass.
func (s *stage) wait(span time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(span)
}

// breaks lets the journal fail from now on; nil ends that.
func (s *stage) breaks(reason error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken = reason
}

// Used implements postgres.Journal.
func (s *stage) Used(ctx context.Context, tx pgx.Tx, token ledger.Token) error {
	s.prove(epochs.Proven{Consumed: []wire.ID{token.Claims.ID}})
	return s.write(ctx, tx, "used", token)
}

// Replaced implements postgres.Journal.
func (s *stage) Replaced(ctx context.Context, tx pgx.Tx, token ledger.Token) error {
	return s.write(ctx, tx, "replaced", token)
}

// Revoked implements postgres.Journal.
func (s *stage) Revoked(ctx context.Context, tx pgx.Tx, by revocations.Revocation, ended []wire.ID) error {
	s.prove(epochs.Proven{Epoch: by.Epoch, Revision: by.Number})
	text := fmt.Sprint(by.Reach, " ", by.Number, " ", len(ended))
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: "revoked", Content: []byte(text)})
}

// prove adds something to the evidence chain.
func (s *stage) prove(more epochs.Proven) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chain.Issued = append(s.chain.Issued, more.Issued...)
	s.chain.Consumed = append(s.chain.Consumed, more.Consumed...)
	s.chain.Epoch = max(s.chain.Epoch, more.Epoch)
	s.chain.Revision = max(s.chain.Revision, more.Revision)
}

// Proven implements epochs.Chain.
func (s *stage) Proven(context.Context, time.Time) (epochs.Proven, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chain, nil
}

// write puts the identifier of a token into the outbox.
func (s *stage) write(ctx context.Context, tx pgx.Tx, kind string, token ledger.Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	message := outbox.Message{ID: wire.NewID(), Kind: kind, Content: []byte(token.Claims.ID)}
	return errors.Join(s.broken, outbox.Put(ctx, tx, message))
}

// wish returns a token that a request asks for, valid for a minute.
func (s *stage) wish(plan wire.ID, attempt int, key string) ledger.Token {
	s.t.Helper()
	at, err := s.instances[0].Position(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	now := s.now()
	claims := tokens.Claims{
		ID: wire.NewID(), Subject: "p-01h2xcejqtf2nbrexx3vqjhp41", Area: "finance", Action: "payment.create",
		Tool: "erp-payments@3.2.0", Step: callctx.Step{Plan: plan, Number: 1, Attempt: attempt},
		Parameters: payment, Epoch: at.Epoch, IssuedAt: now.Unix(), Expires: now.Unix() + 60,
		Decisions: tokens.Decisions{Access: wire.NewID(), Reservation: wire.NewID(), Gateway: wire.NewID()},
	}
	run := wire.NewID()
	return ledger.Token{
		Basis:  revocations.Basis{Seen: at.Number, Authorized: now, SignedIn: now.Add(-time.Hour)},
		Claims: claims, Run: run, Reaches: claims.Reaches(run, ""), State: ledger.Reserved,
		Request: wire.SHA256([]byte(key)), Content: wire.SHA256([]byte("content of " + key)),
	}
}

// issued returns a token that has left K19.
func (s *stage) issued(plan wire.ID, attempt int, key string) ledger.Token {
	s.t.Helper()
	made, err := s.instances[0].Reserve(s.t.Context(), s.wish(plan, attempt, key))
	if err != nil {
		s.t.Fatal(err)
	}
	gone, err := s.instances[0].Leave(s.t.Context(), made.Claims.ID, signingKey)
	if err != nil {
		s.t.Fatal(err)
	}
	return gone
}

// together runs work many times at once.
func together(times int, work func(index int)) {
	var group sync.WaitGroup
	for index := range times {
		group.Go(func() { work(index) })
	}
	group.Wait()
}

// breakConnections ends connections of both instances every few milliseconds, until the returned
// function is called.
func (s *stage) breakConnections() (end func()) {
	ctx, cancel := context.WithCancel(s.t.Context())
	var chaos sync.WaitGroup
	chaos.Go(func() {
		for ctx.Err() == nil {
			// The connection of this statement can be the next one that breaks.
			_ = s.database.Write(ctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
WHERE usename = current_user AND pid <> pg_backend_pid() AND random() < 0.5`)
				return err
			})
			time.Sleep(3 * time.Millisecond)
		}
	})
	return func() {
		cancel()
		chaos.Wait()
	}
}

// execute changes the database beside the ledger.
func (s *stage) execute(statement string, arguments ...any) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), statement, arguments...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

// count returns a number from the database. A connection that was broken is only noticed when it is
// used, so there are as many tries as there can be connections.
func (s *stage) count(statement string, arguments ...any) (found int) {
	s.t.Helper()
	var err error
	for range 11 {
		err = s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
			return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(&found)
		})
		if err == nil {
			return found
		}
	}
	s.t.Fatal(err)
	return 0
}

// proven returns how often the journal has something about a token.
func (s *stage) proven(kind string, id wire.ID) int {
	s.t.Helper()
	return s.count("SELECT count(*) FROM outbox WHERE kind = $1 AND content = $2", kind, []byte(id))
}
