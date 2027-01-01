// Tests of taking the data of a person out of the tables, step by step.

package postgres_test

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
)

func TestAnErasureGoesInSteps(t *testing.T) {
	made, ctx := open(t), t.Context()
	for number, person := range []string{"anna", "anna", "ben", "anna"} {
		made.add(record(person, strconv.Itoa(number)), true)
	}
	if err := made.AddPersonal(ctx, anna, "k12.user/test@1", []byte("wrapped")); err != nil {
		t.Fatal(err)
	}
	known := people.Known{people.During("sales", noon): people.Hash("anna")}
	step := func() (found postgres.Found) {
		err := made.database.Write(ctx, func(tx pgx.Tx) (err error) {
			if found, err = postgres.Find(ctx, tx, anna, known, 2); err != nil {
				return err
			}
			return postgres.Erase(ctx, tx, anna, known, found)
		})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	steps := []string{}
	for found := step(); !found.Nothing(); found = step() {
		steps = append(steps, fmt.Sprintf("%d %s", len(found.Records), found.Store))
	}
	if got := fmt.Sprint(steps); got != "[2 wrapped 1 ]" {
		t.Errorf("steps: %s", got)
	}
	left := made.text(`SELECT concat_ws(' ', count(*), count(principal), min(encode(principal, 'escape')),
  (SELECT string_agg(encode(hash, 'escape'), ' ') FROM holder), (SELECT count(*) FROM personal.store)) FROM record`)
	if left != "4 1 ben ben 0" {
		t.Errorf("records, those of somebody, people, stores: %s", left)
	}
}

// An export goes on after the record that it is given, and only knows the person.
func TestAnExportHasPages(t *testing.T) {
	made, ctx := open(t), t.Context()
	first, second, other := record("anna", "one"), record("anna", "two"), record("ben", "three")
	first.ID, second.ID = min(first.ID, second.ID), max(first.ID, second.ID)
	made.add(first, true)
	made.add(second, true)
	made.add(other, true)
	made.rate(first.ID, "about one", "helpful", 2)
	known := people.Known{people.During("sales", noon): people.Hash("anna")}
	after := ""
	for page, wanted := range []string{string(first.ID) + " true true", string(second.ID) + " false false", ""} {
		got := ""
		err := made.database.Read(ctx, func(tx pgx.Tx) error {
			found, err := postgres.Records(ctx, tx, known, after, 1)
			if len(found) == 1 {
				after = string(found[0].ID)
				got = fmt.Sprint(after, " ", found[0].Feedback != nil, " ", found[0].Words != nil)
			}
			return err
		})
		if err != nil || got != wanted {
			t.Errorf("page %d has %q instead of %q, %v", page+1, got, wanted, err)
		}
	}
}
