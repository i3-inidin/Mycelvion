// Tests of finding and deleting what is over.

package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

const ben wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"

// gone returns who has left before a time.
func (s *stage) gone(before time.Time) []postgres.Leaver {
	s.t.Helper()
	found, err := s.Leavers(s.t.Context(), before)
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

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

// Anna has a store. The days are when something became true at K02, in the order in which K12 hears it. It is
// better to note somebody who is there than to lose somebody who has left: K02 is asked in the end.
func TestNoOldNewsTakesANoteAway(t *testing.T) {
	made, ctx := open(t), t.Context()
	if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	day := func(number int) time.Time { return noon.AddDate(0, 0, number) }
	for _, each := range []struct {
		what  string
		leave bool
		day   int
		since string
	}{
		{"they leave", true, 5, "5"},
		{"the same comes again", true, 5, "5"},
		{"they were there before that", false, 3, "5"},
		{"they are back", false, 7, "none"},
		{"they left before that", true, 5, "5"},
		{"they leave again", true, 9, "9"},
		{"the first time comes again", true, 5, "9"},
		{"they leave once more, and nobody said that they came back", true, 12, "12"},
	} {
		tell := made.Return
		if each.leave {
			tell = func(ctx context.Context, person wire.Pseudonym, at time.Time) error {
				return made.Leave(ctx, person, at, at)
			}
		}
		if err := tell(ctx, anna, day(each.day)); err != nil {
			t.Fatal(err)
		}
		since := "none"
		if found := made.gone(day(99)); len(found) == 1 {
			since = fmt.Sprint(int(found[0].Since.Sub(noon).Hours()) / 24)
		}
		if since != each.since {
			t.Errorf("%s: gone since %s instead of %s", each.what, since, each.since)
		}
	}
	if len(made.gone(day(12))) != 0 {
		t.Error("somebody is found before their time")
	}
}

// knows reports whether Anna, who has the only store, counts at a time as somebody of whom K12 has heard.
func (s *stage) knows(at time.Time) bool {
	s.t.Helper()
	owners, err := s.Owners(s.t.Context(), at)
	if err != nil || len(owners) != 1 {
		s.t.Fatalf("the owners are %v, %v", owners, err)
	}
	return owners[0].Noted
}

// The clock of K02 is 40 days behind, and K12 hears the same event twice. Only news from after the time of K02
// takes the note away.
func TestTheTimeOfHearingCounts(t *testing.T) {
	made, ctx := open(t), t.Context()
	if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	left := noon.AddDate(0, 0, -40)
	for _, heard := range []time.Time{noon, noon.AddDate(0, 0, 1)} {
		if err := made.Leave(ctx, anna, left, heard); err != nil {
			t.Fatal(err)
		}
		if early, found := made.gone(heard), made.gone(heard.Add(time.Second)); len(early) != 0 || len(found) != 1 {
			t.Errorf("heard at %s: found %v too early, and then %v", heard, early, found)
		}
		// A note whose hearing has not come yet is none for the comparison.
		if made.knows(heard.Add(-time.Second)) || !made.knows(heard) {
			t.Errorf("heard at %s: known too early, or not then", heard)
		}
	}
	if err := made.Return(ctx, anna, left.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if found := made.gone(noon.AddDate(1, 0, 0)); len(found) != 0 {
		t.Errorf("who is back is still noted: %v", found)
	}
}

// Ben has no store, so nothing is noted about them.
func TestAWrongNoteGoesUnlessItWasRenewed(t *testing.T) {
	made, ctx := open(t), t.Context()
	if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	for _, person := range []wire.Pseudonym{anna, ben} {
		if err := made.Leave(ctx, person, noon, noon); err != nil {
			t.Fatal(err)
		}
	}
	late := noon.AddDate(0, 0, 1)
	later, before := late.AddDate(0, 0, 1), made.gone(late)
	if len(before) != 1 || before[0].Person != anna {
		t.Fatalf("noted: %v", before)
	}
	if err := made.Leave(ctx, anna, late, late); err != nil {
		t.Fatal(err)
	}
	if err := made.Drop(ctx, before[0]); err != nil || len(made.gone(later)) != 1 {
		t.Errorf("what K02 has said meanwhile is lost, %v", err)
	}
	if err := made.Drop(ctx, made.gone(later)[0]); err != nil || len(made.gone(later)) != 0 {
		t.Errorf("the wrong note stays, %v", err)
	}
}

func TestOnlyTheStoreThatAProcessEndsGoes(t *testing.T) {
	made, ctx := open(t), t.Context()
	if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	if err := made.Leave(ctx, anna, noon, noon); err != nil {
		t.Fatal(err)
	}
	process := made.gone(noon.AddDate(0, 0, 1))[0].Process
	for _, each := range []struct {
		process wire.ID
		left    bool
	}{{wire.NewID(), true}, {process, false}} {
		if err := made.DeletePersonal(ctx, anna, each.process); err != nil {
			t.Fatal(err)
		}
		if _, left, err := made.Personal(ctx, anna); err != nil || left != each.left {
			t.Errorf("the store is there: %t, %v", left, err)
		}
	}
	// Anna is back and has begun a new store. Whoever comes late with the end of the old one changes nothing.
	if err := made.AddPersonal(ctx, anna, "k12.user/test@2", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	if err := made.DeletePersonal(ctx, anna, process); err != nil {
		t.Fatal(err)
	}
	if _, left, err := made.Personal(ctx, anna); err != nil || !left {
		t.Errorf("the new store is gone, %v", err)
	}
}
