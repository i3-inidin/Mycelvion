// Tests of the question whether the database was compared with the evidence chain. The comparison itself is tested with
// the whole unit.

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
)

// saved writes the time of a comparison and returns what the database says then.
func saved(t *testing.T, database *store.Store, began time.Time) (found compared) {
	t.Helper()
	err := database.Write(t.Context(), func(tx pgx.Tx) (err error) {
		if _, err := tx.Exec(t.Context(), saveComparison, began); err != nil {
			return err
		}
		found, err = readCompared(t.Context(), tx, lockComparison)
		return err
	})
	if err != nil || found.until == nil || !found.until.Equal(began) || found.place.server.IsZero() ||
		found.place.database == 0 || found.place.table == 0 {
		t.Fatalf("saved %+v, %v", found, err)
	}
	return found
}

func TestOnlyAComparedDatabaseCounts(t *testing.T) {
	steps, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	database, state := storetest.Open(t, servicetest.New(t), steps), NewComparison()
	expect := func(when string, wanted error) {
		t.Helper()
		err := database.Read(t.Context(), func(tx pgx.Tx) error { return state.checkHolds(t.Context(), tx) })
		if !errors.Is(err, wanted) {
			t.Errorf("%s: %v instead of %v", when, err, wanted)
		}
	}
	noon := time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	now := saved(t, database, noon)
	expect("another instance has compared it", losses.ErrNotCompared)
	state.finished(now)
	expect("compared", nil)

	later := noon.Add(time.Minute)
	state.finished(compared{until: &later, place: now.place})
	expect("put back to an earlier time", losses.ErrNotCompared)
	// The time of the comparison is there, but a refusal that came after it can be missing.
	for when, change := range map[string]func(*place){
		"on another server":   func(p *place) { p.server = p.server.Add(-time.Hour) },
		"in another database": func(p *place) { p.database++ },
		"in another table":    func(p *place) { p.table++ },
	} {
		before := now
		change(&before.place)
		state.finished(before)
		expect(when, losses.ErrNotCompared)
	}
	state.finished(now)
	saved(t, database, later)
	expect("another instance has compared it again", nil)
}

func TestOnlyAHoldInForceStopsErasures(t *testing.T) {
	steps, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	database, state := storetest.Open(t, servicetest.New(t), steps), NewComparison()
	noon := time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	state.finished(saved(t, database, noon))
	hold := string(wire.NewID())
	for _, step := range []struct {
		statement string
		arguments []any
		wanted    error
	}{
		{insertLoss, []any{string(wire.NewID()), "erasure", "sales", noon}, nil},
		{insertLoss, []any{hold, losses.ProposedHold, "sales", noon}, nil},
		{handleLosses, []any{noon}, nil},
		{insertLoss, []any{hold, losses.LegalHold, "sales", noon.Add(time.Minute)}, losses.ErrHolds},
		{handleLosses, []any{noon}, losses.ErrHolds},
		{handleLosses, []any{noon.Add(time.Minute)}, nil},
		{insertLoss, []any{hold, losses.LegalHold, "sales", noon.Add(time.Hour)}, nil},
	} {
		err := database.Write(t.Context(), func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), step.statement, step.arguments...)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		err = database.Read(t.Context(), func(tx pgx.Tx) error { return state.checkHolds(t.Context(), tx) })
		if !errors.Is(err, step.wanted) {
			t.Errorf("after %s %v: %v instead of %v", step.statement, step.arguments, err, step.wanted)
		}
	}
}
