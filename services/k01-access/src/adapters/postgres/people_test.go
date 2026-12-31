package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// many gives the person of begin so many further sessions, the first of which began before all others.
const many = `INSERT INTO session (value_hash, id, person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends)
SELECT convert_to('value ' || number, 'UTF8'), '00000000-0000-7000-8000-' || lpad(number::text, 12, '0'),
  person, areas, area, signed_in, identity_key, identity_wrapped, identity, run, ends
FROM session, generate_series(1, $1) AS number`

// newPeople returns what the unit keeps about people: anna is signed in, and the queue is empty.
func newPeople(t *testing.T, heard *ends) (*postgres.People, *queue, *session.Session) {
	t.Helper()
	q := newQueue(t)
	sessions, begun := beginIn(t, heard, q.database, q.box)
	return postgres.NewPeople(sessions, q.Messages), q, begun
}

func TestAnExportHasAllThatThereIsAboutAPerson(t *testing.T) {
	people, q, begun := newPeople(t, &ends{})
	given := text(ben, begun.Person)
	q.sends(given, text(ben))
	q.finds(begun.Person, "works")
	q.change(many, 199)
	export := func(after wire.ID) personal.Page {
		page, err := people.Export(q.ctx, after, func(context.Context, pgx.Tx) (wire.Pseudonym, error) {
			return begun.Person, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := export("")
	if len(first.Records) != 200 || first.Next != begun.ID || first.Records[199].What != personal.Session {
		t.Fatalf("the first page has %d records and leads to %q", len(first.Records), first.Next)
	}
	if connection := first.Records[199].Connection; connection != "partners" {
		t.Errorf("the connection of the session is %q", connection)
	}
	last := export(first.Next)
	if len(last.Records) != 1 || last.Next != "" {
		t.Fatalf("the last page is %+v", last)
	}
	told := last.Records[0]
	if told.ID != given.ID || told.What != personal.Message || len(told.Texts) != 2 || told.Delivered.IsZero() ||
		!told.Seen.IsZero() || !told.Until.Equal(given.Until.Time) {
		t.Errorf("the message is %+v", told)
	}
	refused := errors.New("no request")
	_, err := people.Export(q.ctx, "", func(context.Context, pgx.Tx) (wire.Pseudonym, error) { return "", refused })
	if !errors.Is(err, refused) {
		t.Errorf("without a request: %v", err)
	}
}

// The words of a message can name somebody. They go with the last one who could read them, and not before.
func TestWordsGoWithTheLastOfTheirPeople(t *testing.T) {
	people, q, begun := newPeople(t, &ends{})
	both, alone := text(begun.Person, ben), task(begun.Person)
	q.sends(both, alone)
	erase := func(person wire.Pseudonym) {
		t.Helper()
		err := q.database.Write(q.ctx, func(tx pgx.Tx) error {
			_, err := people.Erase(q.ctx, tx, person)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	erase(begun.Person)
	q.wordless(alone.ID)
	if found := q.finds(ben, "works").Messages; len(found) != 1 || found[0].Subject != "Willkommen" {
		t.Errorf("ben finds %+v", found)
	}
	erase(ben)
	q.wordless(both.ID, alone.ID)
	q.is(both, 0, 1, 1, 0, 0)
	q.is(alone, 0, 0, 1, 0, 0)
	_, err := q.Send(q.ctx, &server.Request{}, both, func(message.State) *server.Answer { return nil })
	if !errors.Is(err, message.ErrOther) {
		t.Errorf("the message comes again: %v", err)
	}
}

// Neither of two people who go at the same moment may leave the words to the other one.
func TestWordsGoWithTwoPeopleAtTheSameMoment(t *testing.T) {
	people, q, begun := newPeople(t, &ends{})
	var gone []wire.ID
	for range 10 {
		both := text(begun.Person, ben)
		q.sends(both)
		var arrived, done sync.WaitGroup
		arrived.Add(2)
		for _, person := range []wire.Pseudonym{begun.Person, ben} {
			done.Go(func() {
				arrive := sync.OnceFunc(arrived.Done)
				defer arrive()
				err := q.database.Write(q.ctx, func(tx pgx.Tx) error {
					arrive()
					arrived.Wait()
					_, err := people.Erase(q.ctx, tx, person)
					return err
				})
				if err != nil {
					t.Errorf("%s: %v", person, err)
				}
			})
		}
		done.Wait()
		gone = append(gone, both.ID)
		q.wordless(gone...)
		q.is(both, 0, 0, 2, 0, 0)
	}
}

// The sender keeps its numbers, and somebody else their messages.
func TestAnErasureTakesEverythingThatNamesAPerson(t *testing.T) {
	heard := &ends{}
	people, q, begun := newPeople(t, heard)
	got, missed := text(begun.Person, ben), text(begun.Person, ben)
	q.sends(got)
	q.finds(begun.Person, "works")
	q.sends(missed)
	for _, each := range []struct {
		person wire.Pseudonym
		known  bool
	}{{"p-01h2xcejqtf2nbrexx3vqjhp43", false}, {begun.Person, true}} {
		var named, erased, left bool
		err := q.database.Write(q.ctx, func(tx pgx.Tx) (err error) {
			if named, err = people.Named(q.ctx, tx, each.person); err != nil {
				return err
			}
			if erased, err = people.Erase(q.ctx, tx, each.person); err != nil {
				return err
			}
			left, err = people.Named(q.ctx, tx, each.person)
			return err
		})
		if named != each.known || erased != each.known || left || err != nil {
			t.Errorf("%s: known %t, erased %t, left %t, %v", each.person, named, erased, left, err)
		}
	}
	if len(heard.known) != 1 || heard.known[begun.ID] != session.Ended {
		t.Errorf("the ends are %v", heard.known)
	}
	q.is(got, 1, 1, 0, 0, 0)
	q.is(missed, 1, 0, 1, 0, 0)
	if found := q.finds(ben, "works"); len(found.Messages) != 2 {
		t.Errorf("ben finds %+v", found)
	}
}
