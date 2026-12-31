// The choice of models: what K09 has heard about it, and the work that waits for a change.

package records

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
)

const (
	choice     = "SELECT change, settled <= now() FROM model_choice"
	noteChange = `UPDATE model_choice
SET change = change + 1, settled = greatest(settled, now() + make_interval(secs => $1))`
	// Work that somebody changes at this moment needs nothing: it was taken up, ordered again or dropped.
	recall = `UPDATE job SET due = settled FROM model_choice
WHERE (kind, object, revision) IN (SELECT kind, object, revision FROM job WHERE refused FOR UPDATE SKIP LOCKED)`
	// While somebody puts refused work back, the choice does not change. So work that was refused before a
	// change is either found by it or knows of it.
	holdChoice = "SELECT FROM model_choice FOR SHARE"
)

// Choice returns what is known about the choice of models.
func (d *Database) Choice(ctx context.Context) (known knowledge.Choice, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, choice).Scan(&known.Change, &known.Settled)
	})
	return known, err
}

// ChoiceChanged notes that K10 may allow models that it did not allow before, and gives the work that was
// refused its turn once everybody decides by the change.
func (d *Database) ChoiceChanged(ctx context.Context, settling time.Duration) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, noteChange, settling.Seconds()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, recall)
		return err
	})
}
