// The smallest component that keeps data of people: an example for those that take this library over,
// and a holder that really acts for the tests of K17.

package privacytest

import (
	"context"
	_ "embed"
	"net/http"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// simulatedPage is how many records an export of the simulation has at a time, and a step of its
	// erasure deletes; both are small, so that a test sees more than one.
	simulatedPage = 2
	// simulatedRecords is what the simulation has about everybody whom a test gives it.
	simulatedRecords = 5
)

//go:embed generated/k16.budget.v1.json
var budgetText []byte

// Budget is the contract of the simulation, k16.budget.v1. Only its export is built.
var Budget = contract.MustLoad(budgetText)

// Simulation is a K16 that has nothing but usage records of people. It needs a database, the event
// transport and K17, like the real one.
type Simulation struct {
	// Ended is the part of the same name of the library, for its own tests.
	Ended func(ctx context.Context, tx pgx.Tx, end privacy.End) error
	// Open is what the simulation leaves to the controller at the end of every erasure; empty means
	// nothing.
	Open string

	database *store.Store
	holder   *privacy.Holder
}

// Component returns the unit of the simulation.
func (s *Simulation) Component() unit.Component {
	return unit.Component{Workload: "k16", Version: "simulated", Catalogue: problem.Shared("k16"), Build: s.build}
}

// tables are those of the simulation itself.
func tables() fstest.MapFS {
	return fstest.MapFS{"0001_usage.sql": {Data: []byte(
		"CREATE TABLE usage (id uuid PRIMARY KEY, at timestamptz NOT NULL DEFAULT now(), person text NOT NULL)")}}
}

// build connects the unit as a real component does: the tables of the library beside its own, a client
// of K17, and its duties.
func (s *Simulation) build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	if s.database, err = store.Open(ctx, base, tables(), "", privacy.Tables()); err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, nil)
	if err != nil {
		return nil, err
	}
	s.holder, err = privacy.Follow(base, privacy.Parts{
		Calls:    kernel.Client(privacy.Provider(base.Settings.Address("K17_ADDRESS"))),
		Database: s.database, Bus: bus, Own: Budget, Ended: s.Ended,
	}, privacy.Duties{Access: s.access, Erasure: s.erase, Rectification: s.leave, Objection: s.leave})
	if err != nil {
		return nil, err
	}
	return base.Serve(kernel.Guarded(s.holder.Complete(nil), server.Provided{
		Contract: Budget, Handlers: server.Handlers{"exportUsage": s.export},
	}))
}

// access offers the records of a person to K17.
func (s *Simulation) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	count, err := s.count(ctx, tx, task.Subject)
	if err != nil || count == 0 {
		return privacy.NothingHeld(), err
	}
	return privacy.HandsOver(), nil
}

// erase deletes some records of a person at a time.
func (s *Simulation) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	done, err := tx.Exec(ctx, "DELETE FROM usage WHERE id IN (SELECT id FROM usage WHERE person = $1 LIMIT $2)",
		string(task.Subject), simulatedPage)
	if err != nil {
		return privacy.Answer{}, err
	}
	if done.RowsAffected() == 0 && s.Open != "" {
		return privacy.LeavesOpen(s.Open, privacy.Proof{}), nil
	}
	if done.RowsAffected() == 0 {
		return privacy.NothingHeld(), nil
	}
	return privacy.GoesOn(time.Time{}, privacy.Proof{}), nil
}

// leave leaves the decision to the controller, because the records are measurements.
func (s *Simulation) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	count, err := s.count(ctx, tx, task.Subject)
	if err != nil || count == 0 {
		return privacy.NothingHeld(), err
	}
	return privacy.LeavesOpen("usage records are measurements of calls", privacy.Proof{}), nil
}

// export answers K17 with a page of records.
func (s *Simulation) export(ctx context.Context, asked *server.Request) (*server.Answer, error) {
	page, last := map[string]any{}, ""
	records := []map[string]any{}
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		person, err := s.holder.Person(ctx, tx, asked)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id::text, at FROM usage
			WHERE person = $1 AND ($2 = '' OR id > nullif($2, '')::uuid) ORDER BY id LIMIT $3`,
			string(person), asked.Query.Get("after"), simulatedPage+1)
		if err != nil {
			return err
		}
		var id string
		var at time.Time
		_, err = pgx.ForEachRow(rows, []any{&id, &at}, func() error {
			if len(records) == simulatedPage {
				page["next"] = last
				return nil
			}
			last = id
			records = append(records, map[string]any{
				"id": id, "time": wire.At(at), "area": "main", "task": "chat.answer", "run": wire.NewID(),
				"cost_cents": 1,
			})
			return nil
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	page["records"] = records
	return server.JSON(http.StatusOK, page), nil
}

// count returns how many records there are about a person.
func (s *Simulation) count(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (count int, err error) {
	err = tx.QueryRow(ctx, "SELECT count(*) FROM usage WHERE person = $1", string(person)).Scan(&count)
	return count, err
}

// Give lets the running simulation have records about a person.
func (s *Simulation) Give(t *testing.T, person wire.Pseudonym) {
	t.Helper()
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		for range simulatedRecords {
			_, err := tx.Exec(t.Context(), "INSERT INTO usage (id, person) VALUES ($1, $2)",
				string(wire.NewID()), string(person))
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Restore puts the database back to a time before every request: the library has kept nothing.
func (s *Simulation) Restore(t *testing.T) {
	t.Helper()
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "TRUNCATE privacy_request, privacy_complete")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Reopen puts a request back to where it was before the component acted on it, as in a backup from that moment.
func (s *Simulation) Reopen(t *testing.T, request wire.ID) {
	t.Helper()
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "UPDATE privacy_complete SET until = until - interval '1 hour'"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE privacy_request
SET state = 'waiting', begun = false, confirmation = '{}', next = now() WHERE request = $1`, string(request))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Knows reports whether the component has a request that is not confirmed.
func (s *Simulation) Knows(t *testing.T, request wire.ID) (found bool) {
	t.Helper()
	err := s.database.Read(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT EXISTS
(SELECT FROM privacy_request WHERE request = $1 AND state <> 'confirmed')`, string(request)).Scan(&found)
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// Has reports whether the running simulation has records about a person.
func (s *Simulation) Has(t *testing.T, person wire.Pseudonym) bool {
	t.Helper()
	count := 0
	err := s.database.Read(t.Context(), func(tx pgx.Tx) (err error) {
		count, err = s.count(t.Context(), tx, person)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return count > 0
}
