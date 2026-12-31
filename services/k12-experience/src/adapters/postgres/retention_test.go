// Tests of finding and deleting what is over.

package postgres_test

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

const ben wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"

func TestWhatIsOldEnoughGoes(t *testing.T) {
	made, ctx, during := open(t), t.Context(), people.During("sales", noon)
	late := record("anna", "late")
	late.Recorded = noon.AddDate(0, 6, 0)
	for _, kept := range []runs.Kept{record("anna", "one"), record("anna", "two"), record("ben", "three"), late} {
		made.add(kept, true)
	}
	erased := people.Known{during: people.Hash("ben")}
	if err := made.database.Write(ctx, func(tx pgx.Tx) error {
		found, err := postgres.Find(ctx, tx, ben, erased, 9)
		if err != nil {
			return err
		}
		return postgres.Erase(ctx, tx, ben, erased, found)
	}); err != nil {
		t.Fatal(err)
	}
	// What is left are the records, the people behind them and the keys of the hashes.
	for _, each := range []struct {
		months, people, records, numbers int
		left                             string
	}{{1, 1, 2, 1, "1 1 1"}, {7, 1, 1, 0, "0 0 0"}} {
		before := noon.AddDate(0, each.months, 0)
		holders, err := made.ExpiredHolders(ctx, before)
		if err != nil || len(holders) != each.people || string(holders[0].Pseudonym.Data) != "pseudonym" {
			t.Fatalf("holders: %v, %v", holders, err)
		}
		records, err := made.Expired(ctx, holders[0].Period, holders[0].Hash, before)
		if err != nil || len(records) != each.records {
			t.Errorf("records: %v, %v", records, err)
		}
		numbers, err := made.ExpiredNumbers(ctx, before)
		if err != nil || len(numbers) != each.numbers {
			t.Errorf("numbers: %v, %v", numbers, err)
		}
		if err := made.DeleteRecords(ctx, append(records, numbers...)); err != nil {
			t.Fatal(err)
		}
		if err := made.Tidy(ctx, before); err != nil {
			t.Fatal(err)
		}
		left := made.text(`SELECT concat_ws(' ', count(*), (SELECT count(*) FROM holder),
  (SELECT count(*) FROM hash_key)) FROM record`)
		if left != each.left {
			t.Errorf("after %d months %s are left instead of %s", each.months, left, each.left)
		}
	}
}

func TestWhoHasLeftIsNotedOnce(t *testing.T) {
	made, ctx := open(t), t.Context()
	if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	// Ben has no store, and nothing is noted about them.
	for number, person := range []wire.Pseudonym{anna, ben, anna} {
		if err := made.Leave(ctx, person, noon.AddDate(0, 0, number)); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(days int) string {
		found, err := made.Leavers(ctx, noon.AddDate(0, 0, days))
		if err != nil {
			t.Fatal(err)
		}
		names := []wire.Pseudonym{}
		for _, each := range found {
			names = append(names, each.Person)
		}
		return fmt.Sprint(names)
	}
	if first, second := gone(0), gone(1); first != "[]" || second != fmt.Sprint([]wire.Pseudonym{anna}) {
		t.Errorf("at first %s, and then %s", first, second)
	}
	if err := made.Return(ctx, anna); err != nil || gone(9) != "[]" {
		t.Errorf("who came back is still noted, %v", err)
	}
}
