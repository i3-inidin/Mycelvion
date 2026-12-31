// How the chain checks its index, and where it keeps what it has found wrong (K13 LLD 3.3).

package index

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// Differs compares entries of the log with their rows, except for the idempotency keys, which only the
// index has. It returns the first one whose row is missing or says something else.
func (i *Index) Differs(ctx context.Context, placed []chain.Placed) (sequence uint64, differs bool, err error) {
	columns, err := columnsOf(placed)
	if err != nil {
		return 0, false, err
	}
	var beyond bool
	err = i.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT placed.sequence,
				placed.sequence > (SELECT coalesce(max(sequence), -1) FROM entries WHERE epoch = $1)
			FROM unnest($2::bigint[], $3::bytea[], $4::timestamptz[], $5::text[], $6::text[], $7::text[],
					$8::text[], $9::text[])
				AS placed (sequence, leaf, accepted, type, source, area, run, principal)
			LEFT JOIN entries e ON e.epoch = $1 AND e.sequence = placed.sequence
			WHERE (e.leaf, e.accepted, e.type, e.source, e.area, e.run, e.principal)
				IS DISTINCT FROM (placed.leaf, placed.accepted, placed.type, placed.source, placed.area,
					placed.run::uuid, placed.principal)
			ORDER BY placed.sequence LIMIT 1`,
			i.epoch, columns.sequences, columns.leaves, columns.accepted, columns.types, columns.sources,
			columns.areas, columns.runs, columns.people).Scan(&sequence, &beyond)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, false, nil
	case err != nil:
		return 0, false, fmt.Errorf("compare entries with the index: %w", err)
	case beyond:
		return 0, false, fmt.Errorf("entry %d: %w", sequence, chain.ErrIncomplete)
	}
	return sequence, true, nil
}

// Remember keeps what was found wrong, or nothing any more.
func (i *Index) Remember(ctx context.Context, at *chain.Spot) error {
	err := i.store.Write(ctx, func(tx pgx.Tx) error {
		if at == nil {
			_, err := tx.Exec(ctx, "DELETE FROM suspect WHERE epoch = $1", i.epoch)
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO suspect (epoch, kind, first_number, second_number)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (epoch) DO UPDATE SET kind = excluded.kind, first_number = excluded.first_number,
				second_number = excluded.second_number`,
			i.epoch, string(at.Kind), at.First, at.Second)
		return err
	})
	if err != nil {
		return fmt.Errorf("remember what was found wrong: %w", err)
	}
	return nil
}

// Remembered returns what was found wrong and is not known to be right again, or nil.
func (i *Index) Remembered(ctx context.Context) (*chain.Spot, error) {
	var kind string
	var at chain.Spot
	err := i.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT kind, first_number, second_number FROM suspect WHERE epoch = $1", i.epoch).
			Scan(&kind, &at.First, &at.Second)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("read what was found wrong: %w", err)
	}
	at.Kind = chain.Kind(kind)
	return &at, nil
}
