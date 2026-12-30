// Taking out of run records what K09 has deleted (K12 LLD 3.5).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
)

const (
	referredObjects = `SELECT DISTINCT object::text FROM record, unnest(objects) AS object
WHERE objects && $1::text[]::uuid[] AND object = ANY ($1::text[]::uuid[])`
	referringRecords = "SELECT id::text FROM record WHERE objects @> ARRAY[$1::uuid] ORDER BY id LIMIT 500"
	// forgetObject leaves that there was a part, and what kind of part it was, so that the reports stay right.
	forgetObject = `UPDATE record SET objects = array_remove(objects, $1::uuid), parts = (
  SELECT jsonb_agg(CASE WHEN (part ->> 'object')::uuid = $1::uuid
    THEN part - '{object,ref,evidence}'::text[] ELSE part END ORDER BY place)
  FROM jsonb_array_elements(parts) WITH ORDINALITY AS each (part, place))
WHERE id = ANY ($2::text[]::uuid[])`
	forgetWords = "UPDATE feedback SET correction = NULL WHERE record = ANY ($1::text[]::uuid[])"

	beginComparison = `INSERT INTO comparison (previous, latest, done) VALUES (0, 0, $1)
ON CONFLICT DO NOTHING`
	lastComparison = "SELECT previous, latest, done FROM comparison"
	keepComparison = "UPDATE comparison SET previous = $1, latest = $2, done = $3"
)

// Referred returns those of the objects that a record names.
func (s *Store) Referred(ctx context.Context, objects []wire.ID) ([]wire.ID, error) {
	return s.ids(ctx, referredObjects, texts(objects))
}

// Referring returns records that name an object, at most as many as one step can change.
func (s *Store) Referring(ctx context.Context, object wire.ID) ([]wire.ID, error) {
	return s.ids(ctx, referringRecords, string(object))
}

// Forget takes an object out of records. The words of people about these runs go with it, because they can
// repeat what the answer has quoted.
func (s *Store) Forget(ctx context.Context, object wire.ID, records []wire.ID) error {
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, forgetObject, string(object), texts(records)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, forgetWords, texts(records))
		return err
	})
}

// Comparison returns the last comparison with the deletion log of K09. The first call begins to follow it.
func (s *Store) Comparison(ctx context.Context, now time.Time) (last deletions.Comparison, err error) {
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, beginComparison, now); err != nil {
			return err
		}
		return tx.QueryRow(ctx, lastComparison).Scan(&last.Previous, &last.Latest, &last.Done)
	})
	return last, err
}

// Compared keeps how far K12 has followed the log.
func (s *Store) Compared(ctx context.Context, done deletions.Comparison) error {
	_, err := s.changes(ctx, keepComparison, done.Previous, done.Latest, done.Done)
	return err
}

// ids returns the identifiers that a statement finds.
func (s *Store) ids(ctx context.Context, statement string, arguments ...any) (found []wire.ID, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, arguments...)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	return found, err
}
