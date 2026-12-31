package postgres_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
)

// shift moves all counts by some minutes.
func shift(t *testing.T, database *store.Store, minutes int) {
	t.Helper()
	ctx := servicetest.Run(t)
	err := database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE counted SET minute = minute + make_interval(mins => $1)", minutes)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEveryoneHasACountOfTheirOwn(t *testing.T) {
	database, _ := open(t)
	counts, ctx := postgres.NewCounts(database), servicetest.Run(t)
	one, app := limit.Who{Person: "p-1", Client: "s-k01"}, limit.Who{Person: "p-1", Client: "s-app"}
	if _, _, err := counts.Add(ctx, one, limit.Calls); err != nil {
		t.Fatal(err)
	}
	// The test must not depend on the end of a minute: these counts belong to the next one, and whoever
	// comes meanwhile counts for it as well.
	shift(t, database, 1)
	for expected := 2; expected <= 3; expected++ {
		count, left, err := counts.Add(ctx, one, limit.Calls)
		if count != expected || left <= 0 || left > 2*time.Minute || err != nil {
			t.Errorf("count %d, %s left, %v; expected %d", count, left, err, expected)
		}
	}
	for _, each := range []struct {
		who  limit.Who
		kind limit.Kind
	}{{one, limit.Questions}, {app, limit.Calls}, {limit.Who{Person: "p-2", Client: "s-k01"}, limit.Calls}} {
		if count, _, err := counts.Add(ctx, each.who, each.kind); count != 1 || err != nil {
			t.Errorf("%+v begins with %d, %v", each, count, err)
		}
	}
}

func TestACountEndsWithItsMinute(t *testing.T) {
	database, _ := open(t)
	counts, ctx, who := postgres.NewCounts(database), servicetest.Run(t), limit.Who{Person: "p-1", Client: "s-k01"}
	for range 2 {
		if _, _, err := counts.Add(ctx, who, limit.Calls); err != nil {
			t.Fatal(err)
		}
	}
	shift(t, database, -1)
	if count, _, err := counts.Add(ctx, who, limit.Calls); count != 1 || err != nil {
		t.Errorf("a new minute begins with %d, %v", count, err)
	}
	shift(t, database, -1)
	if err := counts.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	var rows int
	err := database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM counted").Scan(&rows)
	})
	if rows != 0 || err != nil {
		t.Errorf("%d counts of earlier minutes are left, %v", rows, err)
	}
}
