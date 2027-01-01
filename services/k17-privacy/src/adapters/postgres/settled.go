// How people end what a comparison with the evidence chain has found missing (K17 LLD 3.6).

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
)

const (
	handleLosses = "UPDATE loss SET handled = true WHERE found <= $1 AND NOT handled RETURNING id::text, kind, area"
	countLosses  = "SELECT kind, count(*), max(found) FROM loss WHERE handled = $1 GROUP BY kind ORDER BY kind"
	// lacksKinds also counts what people have dealt with, because the database goes on lacking it, and somebody can
	// notice later that one was left out. Whoever has an ended request of the kind here is not the one who is lacking.
	lacksKinds = `SELECT EXISTS (SELECT FROM loss WHERE kind = ANY($1::text[]) AND area = $2)
  AND NOT EXISTS (SELECT FROM data_request WHERE kind = ANY($1::text[]) AND subject = $3 AND ended IS NOT NULL)`
)

// Lacks implements identity.Losses. K17 does not know whom a loss is about, so it says whether there is one in the area
// that can be about the person. Before the first comparison after a start nobody knows that.
func (l *Losses) Lacks(
	ctx context.Context, area wire.Area, person wire.Pseudonym, kinds []string,
) (lacks bool, err error) {
	err = l.Database.Read(ctx, func(tx pgx.Tx) error {
		if err := l.Comparison.check(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRow(ctx, lacksKinds, kinds, string(area), string(person)).Scan(&lacks)
	})
	return lacks, err
}

// settle lets everything count as dealt with that K17 had found by the time that the administrator names. The evidence
// chain has it before, because one person ends the protection of a legal hold here, and two have set it. It is once at
// each start and before anything new is found, so it never concerns what the administrator cannot have seen.
func (l *Losses) settle(ctx context.Context, tx pgx.Tx) error {
	if l.isSettled || l.Handled.IsZero() {
		return nil
	}
	rows, err := tx.Query(ctx, handleLosses, l.Handled)
	if err != nil {
		return err
	}
	handled, err := pgx.CollectRows(rows, pgx.RowToStructByPos[losses.Loss])
	if err != nil {
		return err
	}
	return l.Journal.Handled(ctx, handled, l.Handled)
}

// remind says at each start what counts as dealt with, as long as the setting is there.
func (l *Losses) remind(ctx context.Context) error {
	if l.isSettled || l.Handled.IsZero() {
		return nil
	}
	handled, err := l.counts(ctx, true)
	if err != nil {
		return err
	}
	for _, each := range handled {
		l.Log.Warn("the database lacks what counts as dealt with by the configuration", "kind", each.Kind,
			"count", each.Number, "reason", "LOSSES_HANDLED_UNTIL is "+wire.At(l.Handled).String())
	}
	l.isSettled = true
	return nil
}

// counts returns how much the database lacks, by its kind: what people have dealt with, or what is left.
func (l *Losses) counts(ctx context.Context, handled bool) (found []losses.Count, err error) {
	err = l.Database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, countLosses, handled)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[losses.Count])
		return err
	})
	return found, err
}
