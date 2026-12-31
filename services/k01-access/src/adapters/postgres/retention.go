// The end of messages (K01 LLD 5.1): 30 days after a message has ended nobody needs it any more, unless a
// legal hold keeps what K01 has about one of its recipients.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The statements of the retention.
const (
	peopleOfOld = "SELECT DISTINCT person FROM delivery WHERE outdated AND person IS NOT NULL ORDER BY person"
	forgetOf    = `DELETE FROM recipient
WHERE (message, place) IN (SELECT message, place FROM delivery WHERE outdated AND person = $1)`
	forgetErased = `DELETE FROM recipient
WHERE (message, place) IN (SELECT message, place FROM delivery WHERE outdated AND person IS NULL)`
	// forgetEmpty takes the messages for which nobody is left, or was from the beginning.
	forgetEmpty = `DELETE FROM message
WHERE until < now() AND NOT EXISTS (SELECT FROM recipient WHERE recipient.message = message.id)`
	// forgetLeavers takes those for whom nothing can come any more: no workflow runs longer than 90 days.
	forgetLeavers = "DELETE FROM leaver WHERE since < now() - interval '90 days'"
)

// Holds knows whether a legal hold keeps what K01 has about a person; privacy.Holds does.
type Holds interface {
	Keep(ctx context.Context, person wire.Pseudonym) (bool, error)
}

// Retention removes messages that nobody needs any more.
type Retention struct {
	store *store.Store
	holds Holds

	mu sync.Mutex
	// overdue is why some are still there; nil if none are.
	overdue error
}

// NewRetention returns the retention of the messages in a database.
func NewRetention(database *store.Store, holds Holds) *Retention {
	return &Retention{store: database, holds: holds}
}

// Forget removes what is too old. Without an answer about holds nothing of a person goes, and the error of
// K17 comes back; the rest goes all the same.
func (r *Retention) Forget(ctx context.Context) error {
	err := errors.Join(r.remove(ctx, forgetErased), r.forgetPeople(ctx), r.remove(ctx, forgetEmpty),
		r.remove(ctx, forgetLeavers))
	r.mu.Lock()
	defer r.mu.Unlock()
	r.overdue = err
	return err
}

// Overdue says why there are messages that are too old, for the health report.
func (r *Retention) Overdue() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.overdue == nil {
		return nil
	}
	return fmt.Errorf("messages that are too old wait: %w", r.overdue)
}

// forgetPeople removes what everybody has of the messages that are too old, if no legal hold keeps it.
func (r *Retention) forgetPeople(ctx context.Context) error {
	var all []wire.Pseudonym
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		all, err = column[wire.Pseudonym](ctx, tx, peopleOfOld)
		return err
	})
	for _, person := range all {
		kept, unknown := r.holds.Keep(ctx, person)
		if unknown != nil {
			return unknown
		}
		if !kept {
			err = errors.Join(err, r.remove(ctx, forgetOf, string(person)))
		}
	}
	return err
}

// remove runs a statement that removes something.
func (r *Retention) remove(ctx context.Context, statement string, arguments ...any) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, statement, arguments...)
		return err
	})
}
