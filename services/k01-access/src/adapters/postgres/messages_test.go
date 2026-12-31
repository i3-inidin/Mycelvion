package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

const (
	anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	ben  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

// queue is an empty queue, with a way to its database.
type queue struct {
	*postgres.Messages

	t        *testing.T
	ctx      context.Context
	database *store.Store
	box      *keys.Box
}

func newQueue(t *testing.T) *queue {
	t.Helper()
	database, box := open(t)
	return &queue{
		Messages: postgres.NewMessages(database, box, servicetest.Catalogue(t, "k01")),
		t:        t, ctx: servicetest.Run(t), database: database, box: box,
	}
}

// text returns a message of K07 to some people in the area works.
func text(recipients ...wire.Pseudonym) *message.Message {
	return &message.Message{
		ID: wire.NewID(), Kind: message.Text, Sender: "k07", Fingerprint: wire.SHA256([]byte("one")),
		Area: "works", Workflow: "onboarding", Run: wire.NewID(), Recipients: recipients,
		Until: wire.At(time.Now().Add(time.Hour)), Content: message.Content{
			Language: "en", Link: "https://example.org/safety", Texts: map[string]message.Wording{
				"de": {Subject: "Willkommen", Text: "Schön, dass Sie da sind."},
				"en": {Subject: "Welcome", Text: "Good to have you here."},
			},
		},
	}
}

// task returns a notice about a task.
func task(recipients ...wire.Pseudonym) *message.Message {
	made := text(recipients...)
	made.Kind, made.About = message.Task, wire.NewID()
	made.Content = message.Content{Title: "Check the invoice"}
	return made
}

// sends hands messages over and returns the state of the last one.
func (q *queue) sends(all ...*message.Message) (state message.State) {
	q.t.Helper()
	for _, each := range all {
		_, err := q.Send(q.ctx, &server.Request{}, each, func(reached message.State) *server.Answer {
			state = reached
			return server.Empty(202)
		})
		if err != nil {
			q.t.Fatal(err)
		}
	}
	return state
}

// finds returns what somebody gets who works in an area and belongs to works as well.
func (q *queue) finds(person wire.Pseudonym, area wire.Area) *message.List {
	q.t.Helper()
	found, err := q.List(q.ctx, message.Reader{Person: person, Area: area, Areas: []wire.Area{area, "works"}},
		message.Page{Language: "de-AT", Limit: 10})
	if err != nil {
		q.t.Fatal(err)
	}
	return found
}

// is checks for how many people a message is queued, delivered, undeliverable, expired and withdrawn.
func (q *queue) is(given *message.Message, wanted ...int) {
	q.t.Helper()
	found, err := q.State(q.ctx, "k07", given.ID)
	numbers := []int{found.Queued, found.Delivered, found.Undeliverable, found.Expired, found.Withdrawn}
	if err != nil || found.ID != given.ID || !slices.Equal(numbers, wanted) {
		q.t.Errorf("the message is %+v, %v, expected %v", found, err, wanted)
	}
}

// change changes the database behind the back of the unit.
func (q *queue) change(statement string, arguments ...any) {
	q.t.Helper()
	err := q.database.Write(q.ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(q.ctx, statement, arguments...)
		return err
	})
	if err != nil {
		q.t.Fatal(err)
	}
}

func TestAMessageWaitsForItsPeople(t *testing.T) {
	q, given := newQueue(t), text(anna, ben)
	if state := q.sends(given); state.Queued != 2 {
		t.Errorf("after it was handed over: %+v", state)
	}
	if found := q.finds(anna, "default"); len(found.Messages) != 0 || found.Unseen != 0 ||
		!slices.Equal(found.Elsewhere, []message.Waiting{{Area: "works", Unseen: 1}}) {
		t.Errorf("in another area anna finds %+v", found)
	}
	q.is(given, 2, 0, 0, 0, 0)
	found := q.finds(anna, "works")
	if len(found.Messages) != 1 || found.Unseen != 1 || found.Elsewhere != nil {
		t.Fatalf("anna finds %+v", found)
	}
	got := found.Messages[0]
	wanted := message.Shown{
		ID: given.ID, Kind: message.Text, Area: "works", Time: got.Time, Workflow: "onboarding",
		Subject: "Willkommen", Text: "Schön, dass Sie da sind.", Language: "de", Link: "https://example.org/safety",
	}
	if got != wanted || time.Since(got.Time.Time).Abs() > time.Minute {
		t.Errorf("anna gets %+v", got)
	}
	q.is(given, 1, 1, 0, 0, 0)
}

// Nobody has seen what somebody else has seen, nor what they have not got yet.
func TestEverybodySeesForThemselves(t *testing.T) {
	q, given, notice := newQueue(t), text(anna, ben), task(ben)
	q.sends(notice, given)
	q.finds(anna, "works")
	for _, person := range []wire.Pseudonym{anna, ben} {
		if err := q.See(q.ctx, person, []wire.ID{given.ID, notice.ID, wire.NewID()}); err != nil {
			t.Fatal(err)
		}
	}
	if found := q.finds(anna, "works"); len(found.Messages) != 1 || !found.Messages[0].Seen || found.Unseen != 0 {
		t.Errorf("after anna has seen it: %+v", found)
	}
	found := q.finds(ben, "works")
	if len(found.Messages) != 2 || found.Unseen != 2 || found.Messages[0].ID != given.ID ||
		found.Messages[1].Title != "Check the invoice" || found.Messages[1].About != notice.About {
		t.Errorf("ben finds %+v", found)
	}
}

func TestTheSameMessageTwiceIsOne(t *testing.T) {
	q, given := newQueue(t), text(anna)
	q.sends(given, given)
	q.is(given, 1, 0, 0, 0, 0)
	for name, change := range map[string]func(other *message.Message){
		"another content": func(other *message.Message) { other.Fingerprint = wire.SHA256([]byte("two")) },
		"another sender":  func(other *message.Message) { other.Sender = "k17" },
	} {
		other := *given
		change(&other)
		_, err := q.Send(q.ctx, &server.Request{}, &other, func(message.State) *server.Answer { return nil })
		if !errors.Is(err, message.ErrOther) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := q.State(q.ctx, "k17", given.ID); !errors.Is(err, message.ErrUnknown) {
		t.Errorf("another component asks about it: %v", err)
	}
	if err := q.Withdraw(q.ctx, "k17", given.ID); !errors.Is(err, message.ErrUnknown) {
		t.Errorf("another component takes it back: %v", err)
	}
}

// Ten in a minute are six seconds from one to the next, also from the last one of a message to the first one
// of the next message of the run. Other messages do not wait for that.
func TestARateHoldsForAWholeRun(t *testing.T) {
	q, first, second, other := newQueue(t), text(anna, ben), text(ben, anna), text(anna)
	first.Rate, second.Rate, second.Run = 10, 10, first.Run
	q.sends(first, second, other)
	var times []int
	err := q.database.Read(q.ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT round(extract(epoch FROM due - min(due) OVER (PARTITION BY run)))::int
FROM recipient JOIN message ON message.id = recipient.message ORDER BY run = $1 DESC, due`, string(first.Run))
		if err != nil {
			return err
		}
		times, err = pgx.CollectRows(rows, pgx.RowTo[int])
		return err
	})
	if err != nil || !slices.Equal(times, []int{0, 6, 12, 18, 0}) {
		t.Errorf("the messages come after %d seconds, %v", times, err)
	}
	found := q.finds(anna, "works")
	if len(found.Messages) != 2 || found.Messages[0].ID != other.ID || found.Messages[1].ID != first.ID {
		t.Errorf("at once anna finds %+v", found)
	}
}

func TestWhatIsTakenBack(t *testing.T) {
	q, given, notice := newQueue(t), text(anna, ben), task(anna, ben)
	q.sends(given, notice)
	q.finds(anna, "works")
	for range 2 {
		for _, each := range []*message.Message{given, notice} {
			if err := q.Withdraw(q.ctx, "k07", each.ID); err != nil {
				t.Fatal(err)
			}
			q.is(each, 0, 1, 0, 0, 1)
		}
	}
	if found := q.finds(anna, "works"); len(found.Messages) != 1 || found.Messages[0].ID != given.ID ||
		found.Unseen != 1 {
		t.Errorf("anna still has %+v", found)
	}
	if found := q.finds(ben, "works"); len(found.Messages) != 0 || found.Unseen != 0 {
		t.Errorf("ben gets %+v", found)
	}
}

func TestPagesFollowEachOther(t *testing.T) {
	q := newQueue(t)
	var wanted, got []wire.ID
	for range 5 {
		each := text(anna)
		q.sends(each)
		wanted = append([]wire.ID{each.ID}, wanted...)
	}
	reader, page := message.Reader{Person: anna, Area: "works"}, message.Page{Limit: 2}
	for range 3 {
		found, err := q.List(q.ctx, reader, page)
		if err != nil || found.Unseen != 5 {
			t.Fatalf("after %q: %+v, %v", page.Before, found, err)
		}
		for _, each := range found.Messages {
			got = append(got, each.ID)
			page.Before = each.ID
		}
	}
	if !slices.Equal(got, wanted) {
		t.Errorf("the pages have %q, expected %q", got, wanted)
	}
	page.Before = wire.NewID()
	if _, err := q.List(q.ctx, reader, page); !errors.Is(err, message.ErrUnknown) {
		t.Errorf("after a message that nobody knows: %v", err)
	}
}

func TestAMessageEnds(t *testing.T) {
	q, given := newQueue(t), text(anna, ben)
	q.sends(given)
	q.finds(anna, "works")
	q.change("UPDATE message SET until = now()")
	q.is(given, 0, 1, 0, 1, 0)
	if err := q.Withdraw(q.ctx, "k07", given.ID); err != nil {
		t.Fatal(err)
	}
	q.is(given, 0, 1, 0, 1, 0)
	if had, late := q.finds(anna, "works"), q.finds(ben, "works"); len(had.Messages) != 1 || len(late.Messages) != 0 {
		t.Errorf("after the end anna finds %+v and ben %+v", had, late)
	}
	q.change("UPDATE message SET until = now() - interval '30 days'")
	if found := q.finds(anna, "works"); len(found.Messages) != 0 || found.Unseen != 0 {
		t.Errorf("30 days later anna finds %+v", found)
	}
	if _, err := q.State(q.ctx, "k07", given.ID); !errors.Is(err, message.ErrUnknown) {
		t.Errorf("30 days later K07 learns %v", err)
	}
}

func TestTheDatabaseDoesNotKnowWhatAMessageSays(t *testing.T) {
	q := newQueue(t)
	q.sends(text(anna))
	readable := 0
	err := q.database.Read(q.ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, "SELECT count(*) FROM message WHERE position('Willkommen'::bytea IN content) > 0").
			Scan(&readable)
	})
	if err != nil || readable != 0 {
		t.Errorf("%d messages can be read, %v", readable, err)
	}
}
