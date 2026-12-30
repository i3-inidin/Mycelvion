// The stage of the tests: a ledger over a real database, a clock and a K02 that the test sets, and a
// journal that keeps what others would hear.

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/api"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

const (
	anna = wire.Pseudonym("p-anna")
	ben  = wire.Pseudonym("p-ben")
	cleo = wire.Pseudonym("p-cleo")
	// gateway is the component that makes the reservations.
	gateway = "k10"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a ledger with everything around it.
type stage struct {
	*postgres.Ledger

	t        *testing.T
	database *store.Store

	mu      sync.Mutex
	clock   time.Time
	groups  map[wire.Pseudonym][]string
	failure error
	asked   int
	heard   []string
	// held are the people whose records a legal hold keeps, and questions those K17 was asked about.
	held      []wire.Pseudonym
	questions []wire.Pseudonym
}

// open returns a ledger in an empty database, at noon in the middle of a month. Figures need three
// people, and Anna and Ben belong to the field staff.
func open(t *testing.T) *stage {
	t.Helper()
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := periods.In("Europe/Tallinn")
	if err != nil {
		t.Fatal(err)
	}
	made := &stage{
		t: t, database: storetest.Open(t, servicetest.New(t), steps),
		clock:  time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC),
		groups: map[wire.Pseudonym][]string{anna: {"g-field"}, ben: {"g-field", "g-all"}},
	}
	made.Ledger = postgres.NewLedger(made.database, api.Catalogue, postgres.Rules{
		Calendar: calendar, Least: 3, Groups: made, Journal: made, Holds: made, Proving: 4, Now: made.now,
	})
	return made
}

// now returns the time of the stage, and set changes it.
func (s *stage) now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

func (s *stage) set(moment time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = moment
}

// Of implements postgres.Groups.
func (s *stage) Of(_ context.Context, person wire.Pseudonym) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	return s.groups[person], s.failure
}

// Keep implements postgres.Holds.
func (s *stage) Keep(_ context.Context, person wire.Pseudonym) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.questions = append(s.questions, person)
	return slices.Contains(s.held, person), s.failure
}

// Reached implements postgres.Journal.
func (s *stage) Reached(_ context.Context, _ pgx.Tx, budget budgets.Budget, _ time.Time, percent int) error {
	s.hear(fmt.Sprintf("%s %d", budget.Scope, percent))
	return nil
}

// Exhausted implements postgres.Journal.
func (s *stage) Exhausted(_ context.Context, _ pgx.Tx, budget budgets.Budget, _ time.Time) error {
	s.hear(fmt.Sprintf("%s exhausted", budget.Scope))
	return nil
}

// Deleted implements postgres.Journal.
func (s *stage) Deleted(_ context.Context, _ pgx.Tx, budget budgets.Budget) error {
	s.hear(fmt.Sprintf("%s deleted", budget.Scope))
	return nil
}

// Began implements postgres.Journal.
func (s *stage) Began(_ context.Context, _ pgx.Tx, length periods.Length, starts time.Time) error {
	s.hear(fmt.Sprintf("%s %s", length, starts.UTC().Format(time.RFC3339)))
	return nil
}

func (s *stage) hear(news string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heard = append(s.heard, news)
}

// expect compares what others have heard since the last time.
func (s *stage) expect(news ...string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.heard, news) {
		s.t.Errorf("others heard %q instead of %q", s.heard, news)
	}
	s.heard = nil
}

// budget adds a budget of the area sales over cents: hard and for a month, unless it is changed.
func (s *stage) budget(
	scope budgets.Scope, subject string, cents int64, change ...func(budget *budgets.Budget),
) wire.ID {
	s.t.Helper()
	made := budgets.Budget{
		ID: wire.NewID(), Area: "sales", Scope: scope, Subject: subject, Amount: money.Cents(cents),
		Period: periods.Month, Hard: true, Thresholds: []int{80, 100},
	}
	for _, each := range change {
		each(&made)
	}
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(s.t.Context(), `INSERT INTO budget
  (id, area, scope, subject, amount, period, hard, thresholds) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			string(made.ID), string(made.Area), string(made.Scope), made.Subject,
			int64(made.Amount), string(made.Period), made.Hard, made.Thresholds)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return made.ID
}

// wish is a call of a person that is estimated to cost so many cents.
func (s *stage) wish(person wire.Pseudonym, cents int64) reservations.Reservation {
	now := s.now()
	return reservations.Reservation{
		ID: wire.NewID(), Component: gateway, Task: "answer", Model: "small", Run: wire.NewID(),
		Costs:  budgets.Attribution{Area: "sales", Principal: person},
		Amount: money.Cents(cents), State: reservations.Open, Created: now, Expires: now.Add(5 * time.Minute),
	}
}

// ask sends a wish to the ledger under a key.
func (s *stage) ask(wish reservations.Reservation, key string) (*server.Answer, error) {
	operation, _ := api.Budget.Operation("reserve")
	request := &server.Request{
		Operation: operation, MediaType: "application/json", Body: []byte("{}"),
		Call:   callctx.Call{Caller: gateway, Token: &callctx.Token{Subject: wish.Costs.Principal}},
		Header: http.Header{"Idempotency-Key": {key}},
	}
	return s.Reserve(s.t.Context(), request, wish, func(made reservations.Reservation) *server.Answer {
		return server.JSON(http.StatusCreated, map[string]string{"id": string(made.ID)})
	})
}

// reserves takes room for a call and returns the reservation.
func (s *stage) reserves(person wire.Pseudonym, cents int64) wire.ID {
	s.t.Helper()
	wish := s.wish(person, cents)
	if _, err := s.ask(wish, string(wish.ID)); err != nil {
		s.t.Fatalf("%d cents of %s: %v", cents, person, err)
	}
	return wish.ID
}

// refuses checks that there is no room for a call.
func (s *stage) refuses(person wire.Pseudonym, cents int64) {
	s.t.Helper()
	wish := s.wish(person, cents)
	if _, err := s.ask(wish, string(wish.ID)); !errors.Is(err, budgets.ErrNoRoom) {
		s.t.Errorf("%d cents of %s: %v", cents, person, err)
	}
}

// uses reserves and commits a call.
func (s *stage) uses(person wire.Pseudonym, cents int64) {
	s.t.Helper()
	s.commits(s.reserves(person, cents), cents)
}

// commits ends a reservation with its cost.
func (s *stage) commits(id wire.ID, cents int64) {
	s.t.Helper()
	if _, err := s.Commit(s.t.Context(), gateway, id, cost(cents)); err != nil {
		s.t.Errorf("commit of %d cents: %v", cents, err)
	}
}

// cost is a commit of so many cents.
func cost(cents int64) reservations.Actual {
	amount := money.Cents(cents)
	return reservations.Actual{Amount: &amount, Usage: reservations.Tokens{Input: 10, Output: 5}}
}

// counts compares the sums of all counters of a budget, in cents.
func (s *stage) counts(budget wire.ID, used, reserved int64) {
	s.t.Helper()
	s.inUse(budget, int64(money.Cents(used)), int64(money.Cents(reserved)))
}

// inUse compares the sums of all counters of a budget, in steps, or of a limit.
func (s *stage) inUse(owner wire.ID, used, reserved int64) {
	s.t.Helper()
	var found [2]int64
	s.query(`SELECT coalesce(sum(used), 0)::bigint, coalesce(sum(reserved), 0)::bigint
FROM counter WHERE owner = $1`, []any{string(owner)}, &found[0], &found[1])
	if found != [2]int64{used, reserved} {
		s.t.Errorf("used and reserved are %v instead of %d and %d", found, used, reserved)
	}
}

// query reads one row.
func (s *stage) query(statement string, arguments []any, into ...any) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(s.t.Context(), statement, arguments...).Scan(into...)
	})
	if err != nil {
		s.t.Fatal(err)
	}
}
