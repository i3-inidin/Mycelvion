package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
)

// holds keeps what there is about some people, or does not answer.
type holds struct {
	kept    []wire.Pseudonym
	asked   []wire.Pseudonym
	failure error
}

// Keep implements postgres.Holds.
func (h *holds) Keep(_ context.Context, person wire.Pseudonym) (bool, error) {
	h.asked = append(h.asked, person)
	return slices.Contains(h.kept, person), h.failure
}

// left returns how many messages and recipients there are.
func (q *queue) left() (messages, recipients int) {
	q.t.Helper()
	err := q.database.Read(q.ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, "SELECT (SELECT count(*) FROM message), (SELECT count(*) FROM recipient)").
			Scan(&messages, &recipients)
	})
	if err != nil {
		q.t.Fatal(err)
	}
	return messages, recipients
}

func TestWhatNobodyNeedsGoes(t *testing.T) {
	q, old, recent := newQueue(t), text(anna, ben), text(anna)
	q.sends(old, recent)
	q.change("UPDATE message SET until = now() - interval '30 days' WHERE id = $1", string(old.ID))
	silent := errors.New("K17 does not answer")
	asked := &holds{kept: []wire.Pseudonym{ben}, failure: silent}
	retention := postgres.NewRetention(q.database, asked)
	for _, step := range []struct {
		name                 string
		change               func()
		wanted               error
		messages, recipients int
	}{
		{"without K17", func() {}, silent, 2, 3},
		{"with a hold", func() { asked.failure = nil }, nil, 2, 2},
		{"after the erasure", func() { q.change("UPDATE recipient SET person = NULL WHERE person = $1", string(ben)) },
			nil, 1, 1},
	} {
		step.change()
		err := retention.Forget(q.ctx)
		overdue := retention.Overdue()
		if !errors.Is(err, step.wanted) || (err == nil) != (step.wanted == nil) || (overdue == nil) != (err == nil) {
			t.Errorf("%s: %v, and the health report says %v", step.name, err, overdue)
		}
		if messages, recipients := q.left(); messages != step.messages || recipients != step.recipients {
			t.Errorf("%s: %d messages for %d people are left", step.name, messages, recipients)
		}
	}
	if !slices.Equal(asked.asked, []wire.Pseudonym{anna, anna, ben}) {
		t.Errorf("K17 was asked about %q", asked.asked)
	}
}
