package postgres_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// many gives the person of begin so many further sessions, the first of which began before all others.
const many = `INSERT INTO session (value_hash, id, person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends)
SELECT convert_to('value ' || number, 'UTF8'), '00000000-0000-7000-8000-' || lpad(number::text, 12, '0'),
  person, areas, area, signed_in, identity_key, identity_wrapped, identity, run, ends
FROM session, generate_series(1, $1) AS number`

func TestAnExportHasAllSessionsOfAPerson(t *testing.T) {
	sessions, database, begun := begin(t, &ends{})
	ctx, people := servicetest.Run(t), postgres.NewPeople(sessions)
	err := database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, many, 200)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	export := func(after wire.ID) (page personal.Page) {
		err := database.Read(ctx, func(tx pgx.Tx) (err error) {
			page, err = people.Export(ctx, tx, begun.Person, after)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := export("")
	if len(first.Records) != 200 || first.Next != first.Records[199].ID || first.Records[0].ID > first.Next {
		t.Fatalf("the first page has %d records and leads to %q", len(first.Records), first.Next)
	}
	last := export(first.Next)
	if len(last.Records) != 1 || last.Records[0].ID != begun.ID || last.Next != "" {
		t.Errorf("the last page is %+v", last)
	}
}

func TestAnErasureTakesEverySession(t *testing.T) {
	heard := &ends{}
	sessions, database, begun := begin(t, heard)
	ctx, people := servicetest.Run(t), postgres.NewPeople(sessions)
	for name, each := range map[wire.Pseudonym]bool{"p-01h2xcejqtf2nbrexx3vqjhp42": false, begun.Person: true} {
		var named, erased, left bool
		err := database.Write(ctx, func(tx pgx.Tx) (err error) {
			if named, err = people.Named(ctx, tx, name); err != nil {
				return err
			}
			if erased, err = people.Erase(ctx, tx, name); err != nil {
				return err
			}
			left, err = people.Named(ctx, tx, name)
			return err
		})
		if named != each || erased != each || left || err != nil {
			t.Errorf("%s: known %t, erased %t, left %t, %v", name, named, erased, left, err)
		}
	}
	if len(heard.known) != 1 || heard.known[begun.ID] != session.Ended {
		t.Errorf("the ends are %v", heard.known)
	}
}
