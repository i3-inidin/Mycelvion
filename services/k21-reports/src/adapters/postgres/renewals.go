// The last days of admissions in the database.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// The statements about admissions. Of two that end on the same day the newer one counts; identifiers sort
// by time.
const (
	extendTerm = `INSERT INTO admission (entry, id, ends) VALUES ($1, $2, $3)
ON CONFLICT (entry) DO UPDATE SET id = excluded.id, ends = excluded.ends
WHERE (excluded.ends, excluded.id) > (admission.ends, admission.id)`
	forgetTerm = "DELETE FROM admission WHERE id = $1"
	oneTerm    = "SELECT id, entry, ends FROM admission WHERE id = $1"
)

// Extend implements desk.Terms.
func (l *ledger) Extend(ctx context.Context, term desk.Term) (bool, error) {
	done, err := l.tx.Exec(ctx, extendTerm, string(term.Entry), string(term.Admission), term.Ends)
	return done.RowsAffected() == 1, err
}

// Forget implements desk.Terms.
func (l *ledger) Forget(ctx context.Context, admission wire.ID) (bool, error) {
	done, err := l.tx.Exec(ctx, forgetTerm, string(admission))
	return done.RowsAffected() == 1, err
}

// Term implements desk.Terms.
func (l *ledger) Term(ctx context.Context, admission wire.ID) (*desk.Term, error) {
	return one(ctx, l.tx, pgx.RowToStructByPos[desk.Term], oneTerm, string(admission))
}
