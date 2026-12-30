package postgres_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/records"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// tables returns the tables that have a principal anywhere in a row.
func (s *stage) tables(principal wire.Pseudonym) (found []string) {
	s.t.Helper()
	err := s.database.Read(s.t.Context(), func(tx pgx.Tx) error {
		rows, err := tx.Query(s.t.Context(),
			"SELECT tablename::text FROM pg_tables WHERE schemaname = current_schema() ORDER BY 1")
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, table := range all {
			var count int
			statement := fmt.Sprintf("SELECT count(*) FROM %s AS entry WHERE strpos(entry::text, $1) > 0",
				pgx.Identifier{table}.Sanitize())
			if err := tx.QueryRow(s.t.Context(), statement, string(principal)).Scan(&count); err != nil {
				return err
			}
			if count > 0 {
				found = append(found, table)
			}
		}
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// erases deletes what is kept about a person and returns whether there was anything.
func (s *stage) erases(person wire.Pseudonym) (found bool) {
	s.t.Helper()
	err := s.database.Write(s.t.Context(), func(tx pgx.Tx) (err error) {
		found, err = s.Erase(s.t.Context(), tx, person)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

// Nobody finds an erased person anywhere, and what the area has spent stays what it was, day by day.
// Calls that run at that time still say what they cost.
func TestAPersonIsErased(t *testing.T) {
	s := open(t)
	field := s.budget(budgets.Group, "g-field", 1000)
	s.budget(budgets.Area, "sales", 1000)
	s.budget(budgets.User, "group:g-field", 1000)
	s.budget(budgets.User, string(anna), 1000)
	s.groups[cleo] = []string{"g-field"}
	late := s.reserves(anna, 3)
	s.set(s.now().Add(time.Hour))
	s.round()
	for _, person := range []wire.Pseudonym{anna, anna, ben, cleo} {
		s.uses(person, 4)
	}
	s.set(s.now().AddDate(0, 0, 1))
	s.uses(anna, 1)
	running := s.reserves(anna, 2)
	before := s.tables(ben)
	if found := s.tables(anna); !slices.Equal(found, []string{"budget", "counter", "once", "reservation", "usage"}) {
		t.Fatalf("Anna is in %q", found)
	}
	if !s.erases(anna) || s.erases(anna) {
		t.Error("there was nothing about Anna, or there still is")
	}
	s.expect("user deleted")
	if found := s.tables(anna); len(found) > 0 {
		t.Errorf("after the erasure Anna is in %q", found)
	}
	if after := s.tables(ben); !slices.Equal(after, before) {
		t.Errorf("Ben is in %q instead of %q", after, before)
	}
	var behind int
	s.query("SELECT cardinality(people) FROM counter WHERE owner = $1", []any{string(field)}, &behind)
	if behind != 3 {
		t.Errorf("%d people are behind the budget of the group", behind)
	}
	for by, wanted := range map[reports.Attribute]string{
		reports.Day:   "[0 []  [ p-ben p-cleo]: 16 for 4, 40 and 20 1 []  []: 1 for 1, 10 and 5]",
		reports.Group: "[0 []  []: 9 for 3, 30 and 15 0 [g-field]  [p-ben p-cleo]: 8 for 2, 20 and 10]",
	} {
		if found := fmt.Sprint(s.parts(by, s.now())); found != wanted {
			t.Errorf("by %s:\n%s\ninstead of\n%s", by, found, wanted)
		}
	}
	s.commits(running, 2)
	s.commits(late, 3)
	wanted := "[0 []  [ p-ben p-cleo]: 22 for 7, 70 and 35]"
	if found := fmt.Sprint(s.parts(reports.Area, s.now())); found != wanted || len(s.tables(anna)) > 0 {
		t.Errorf("after the last commits %s, and Anna is in %q", found, s.tables(anna))
	}
}

// A person learns everything that is kept about each of their calls.
func TestARecordOfAPerson(t *testing.T) {
	s := open(t)
	s.budget(budgets.Group, "g-field", 1000)
	s.uses(ben, 4)
	s.uses(anna, 7)
	first, more, err := s.Records(t.Context(), anna, "")
	if err != nil || more || len(first) != 1 {
		t.Fatalf("the records %+v, more %t: %v", first, more, err)
	}
	got := first[0]
	if got.Cost != *cost(7).Amount || !got.At.Equal(s.now()) || !slices.Equal(got.Costs.Groups, []string{"g-field"}) ||
		got.Costs.Area != "sales" || got.Task != "answer" || got.Usage != cost(7).Usage || got.Run == "" {
		t.Errorf("the record %+v", got)
	}
}

// K17 gets the records of one person in pages, without a gap and without those of others.
func TestTheRecordsOfAPersonInPages(t *testing.T) {
	s := open(t)
	s.uses(ben, 4)
	s.uses(anna, 7)
	err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO usage SELECT uuidv7(), at, area, principal, personal, groups, agent,
  task, model, cost, calls, input_tokens, output_tokens, run
FROM usage, generate_series(1, $2) WHERE principal = $1`, string(anna), records.Page)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	seen, after := map[wire.ID]bool{}, wire.ID("")
	for _, wanted := range []int{records.Page, 1} {
		page, more, err := s.Records(t.Context(), anna, after)
		if err != nil || len(page) != wanted || more != (wanted > 1) {
			t.Fatalf("a page has %d records instead of %d, more %t: %v", len(page), wanted, more, err)
		}
		for _, each := range page {
			seen[each.ID], after = true, each.ID
		}
	}
	if len(seen) != records.Page+1 {
		t.Errorf("K17 gets %d records", len(seen))
	}
}

// Without a name, everybody whose data was erased before would lose their part of the sums.
func TestOnlyPeopleAreErased(t *testing.T) {
	s := open(t)
	for _, somebody := range []wire.Pseudonym{"", "sa-offers"} {
		err := s.database.Write(t.Context(), func(tx pgx.Tx) error {
			_, err := s.Erase(t.Context(), tx, somebody)
			return err
		})
		if err == nil {
			t.Errorf("%q was erased", somebody)
		}
	}
}
