package postgres_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

// notify tells people of an incident and returns the message.
func (q *queue) notify(incident wire.ID, severity string, people ...wire.Pseudonym) *message.Message {
	q.t.Helper()
	made := message.Event{ID: wire.NewID(), At: time.Now()}.OfIncident(incident, severity, "works", people)
	made.Untold = len(people) == 0
	if err := q.Notify(q.ctx, made); err != nil {
		q.t.Fatal(err)
	}
	return made
}

// severities returns those of the incidents that somebody finds.
func (q *queue) severities(person wire.Pseudonym) (all []string) {
	q.t.Helper()
	for _, each := range q.finds(person, "works").Messages {
		all = append(all, each.Severity)
	}
	return all
}

// wordless checks of which messages the words are gone.
func (q *queue) wordless(wanted ...wire.ID) {
	q.t.Helper()
	var found []wire.ID
	err := q.database.Read(q.ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id FROM message
WHERE content IS NULL AND content_key IS NULL AND content_wrapped IS NULL AND workflow IS NULL AND about IS NULL
ORDER BY id`)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	if err != nil || !slices.Equal(found, wanted) {
		q.t.Errorf("the words of %q are gone, %v, expected %q", found, err, wanted)
	}
}

func TestPeopleKnowOnlyTheLastAboutAnIncident(t *testing.T) {
	q, incident := newQueue(t), wire.NewID()
	first := q.notify(incident, "medium", anna, ben)
	q.notify(wire.NewID(), "low", anna)
	if found := q.finds(anna, "works").Messages; len(found) != 2 || found[1].Kind != message.Incident ||
		found[1].About != incident || found[1].Area != "works" || found[1].Text != "" {
		t.Errorf("anna finds %+v", found)
	}
	q.notify(incident, "high", anna, ben)
	if err := q.Notify(q.ctx, first); err != nil {
		t.Fatal(err)
	}
	if found := q.severities(anna); !slices.Equal(found, []string{"high", "low"}) {
		t.Errorf("after the severity has risen anna finds %q", found)
	}
	if err := q.Over(q.ctx, incident); err != nil {
		t.Fatal(err)
	}
	if hers, his := q.severities(anna), q.severities(ben); !slices.Equal(hers, []string{"low"}) || his != nil {
		t.Errorf("after the end anna finds %q and ben %q", hers, his)
	}
}

func TestAnIncidentThatNobodyKnowsCounts(t *testing.T) {
	q, incident := newQueue(t), wire.NewID()
	q.notify(wire.NewID(), "low", anna)
	for _, step := range []struct {
		change func()
		wanted int
	}{
		{func() {}, 0},
		{func() { q.notify(incident, "low") }, 1},
		{func() { q.notify(incident, "high") }, 1},
		{func() { q.notify(incident, "critical", ben) }, 0},
		{func() { q.notify(incident, "critical") }, 1},
		{func() { _ = q.Over(q.ctx, incident) }, 0},
	} {
		step.change()
		if count, err := q.Untold(q.ctx); count != step.wanted || err != nil {
			t.Errorf("%d incidents that nobody knows, %v, expected %d", count, err, step.wanted)
		}
	}
}

func TestNothingReachesWhoHasLeft(t *testing.T) {
	q, had, waits := newQueue(t), text(anna), text(anna, ben)
	q.sends(had)
	q.finds(anna, "works")
	q.sends(waits)
	for range 2 {
		if err := q.Leave(q.ctx, anna); err != nil {
			t.Fatal(err)
		}
	}
	later, alone := text(ben, anna), text(anna)
	q.sends(later, alone, alone)
	q.is(had, 0, 1, 0, 0, 0)
	q.is(waits, 1, 0, 1, 0, 0)
	q.is(later, 1, 0, 1, 0, 0)
	q.is(alone, 0, 0, 1, 0, 0)
	q.wordless(alone.ID)
	if err := q.Return(q.ctx, anna); err != nil {
		t.Fatal(err)
	}
	again := text(anna)
	q.sends(again)
	if found := q.finds(anna, "works").Messages; len(found) != 2 || found[0].ID != again.ID || found[1].ID != had.ID {
		t.Errorf("after her return anna finds %+v", found)
	}
}

func TestWhoHasLeftIsForgotten(t *testing.T) {
	q := newQueue(t)
	for _, person := range []wire.Pseudonym{anna, ben} {
		if err := q.Leave(q.ctx, person); err != nil {
			t.Fatal(err)
		}
	}
	q.change("UPDATE leaver SET since = now() - interval '91 days' WHERE person = $1", string(anna))
	if err := postgres.NewRetention(q.database, &holds{}).Forget(q.ctx); err != nil {
		t.Fatal(err)
	}
	given := text(anna, ben)
	q.sends(given)
	q.is(given, 1, 0, 1, 0, 0)
}
