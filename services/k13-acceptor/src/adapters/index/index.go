// Package index keeps the index of the evidence chain in PostgreSQL (K13 LLD 1 and 3.1).
package index

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// failure is the reason callers get when the database does not answer.
const failure = "halted.log"

//go:embed migrations/*.sql
var files embed.FS

// Index is the index of one epoch.
type Index struct {
	store *store.Store
	epoch int
}

// Open connects to the database of the unit and brings its tables to the version of the program.
func Open(ctx context.Context, base *unit.Base, epoch int) (*Index, error) {
	migrations, err := fs.Sub(files, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	opened, err := store.Open(ctx, base, migrations, failure)
	if err != nil {
		return nil, err
	}
	return &Index{opened, epoch}, nil
}

// Find returns the sequence numbers of those keys that were used before.
func (i *Index) Find(ctx context.Context, keys []chain.Key) (map[chain.Key]uint64, error) {
	sources, names := make([]string, len(keys)), make([]string, len(keys))
	for index, key := range keys {
		sources[index], names[index] = key.Source, key.Key
	}
	found := map[chain.Key]uint64{}
	err := i.store.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT e.source, e.idempotency_key, e.sequence
			FROM unnest($1::text[], $2::text[]) AS asked (source, name)
			JOIN entries e ON e.source = asked.source AND e.idempotency_key = asked.name
			WHERE e.epoch = $3`, sources, names, i.epoch)
		if err != nil {
			return err
		}
		var key chain.Key
		var sequence uint64
		_, err = pgx.ForEachRow(rows, []any{&key.Source, &key.Key, &sequence}, func() error {
			found[key] = sequence
			return nil
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("find keys: %w", err)
	}
	return found, nil
}

// Reserve records entries with their content, all or none, before they go to the log, and drops the
// content of all entries before them. It leaves no gap: a database that was replaced by an older state
// while the unit runs has to be filled from the log first.
func (i *Index) Reserve(ctx context.Context, placed []chain.Placed) error {
	columns, err := columnsOf(placed)
	if err != nil {
		return err
	}
	err = i.store.Write(ctx, func(tx pgx.Tx) error {
		if err := i.complete(ctx, tx, placed[0].Sequence); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		batch.Queue("DELETE FROM pending WHERE (epoch, sequence) < ($1, $2)", i.epoch, placed[0].Sequence)
		columns.queue(batch, i.epoch)
		batch.Queue(`INSERT INTO pending (epoch, sequence, content)
			SELECT $1, * FROM unnest($2::bigint[], $3::bytea[])`, i.epoch, columns.sequences, columns.contents)
		return tx.SendBatch(ctx, batch).Close()
	})
	if err != nil {
		return fmt.Errorf("record entries: %w", err)
	}
	return nil
}

// Contents returns the content that is still recorded from a sequence number on, in order.
func (i *Index) Contents(ctx context.Context, from uint64) ([][]byte, error) {
	var contents [][]byte
	err := i.store.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			"SELECT content FROM pending WHERE epoch = $1 AND sequence >= $2 ORDER BY sequence", i.epoch, from)
		if err != nil {
			return err
		}
		contents, err = pgx.CollectRows(rows, pgx.RowTo[[]byte])
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the last round: %w", err)
	}
	return contents, nil
}

// Restore records entries that the log has and the index lacks. Their keys are lost: the log does not
// have them.
func (i *Index) Restore(ctx context.Context, placed []chain.Placed) error {
	columns, err := columnsOf(placed)
	if err != nil {
		return err
	}
	err = i.store.Write(ctx, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		columns.queue(batch, i.epoch)
		return tx.SendBatch(ctx, batch).Close()
	})
	if err != nil {
		return fmt.Errorf("restore entries: %w", err)
	}
	return nil
}

// Size returns the number of entries in the index.
func (i *Index) Size(ctx context.Context) (uint64, error) {
	var size uint64
	err := i.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(max(sequence) + 1, 0) FROM entries WHERE epoch = $1", i.epoch).
			Scan(&size)
	})
	if err != nil {
		return 0, fmt.Errorf("size of the index: %w", err)
	}
	return size, nil
}

// Leaf returns the leaf of an entry.
func (i *Index) Leaf(ctx context.Context, sequence uint64) (wire.Hash, error) {
	var raw []byte
	err := i.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT leaf FROM entries WHERE epoch = $1 AND sequence = $2", i.epoch, sequence).
			Scan(&raw)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", fmt.Errorf("the index lacks entry %d: %w", sequence, chain.ErrContradiction)
	case err != nil:
		return "", fmt.Errorf("leaf of entry %d: %w", sequence, err)
	}
	return entry.Hash(raw), nil
}

// Probe returns an error when the database takes no writes.
func (i *Index) Probe(ctx context.Context) error {
	err := i.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO probe (tried) VALUES (now())
			ON CONFLICT (single) DO UPDATE SET tried = excluded.tried`)
		return err
	})
	if err != nil {
		return fmt.Errorf("write to the index: %w", err)
	}
	return nil
}

// columns are the rows of entries column by column, as unnest takes them.
type columns struct {
	sequences            []uint64
	leaves, contents     [][]byte
	accepted             []time.Time
	types, sources, runs []string
	areas, people, keys  []*string
}

// columnsOf returns the rows of entries.
func columnsOf(placed []chain.Placed) (*columns, error) {
	made := &columns{}
	for _, each := range placed {
		leaf, err := each.Leaf.Bytes()
		if err != nil {
			return nil, fmt.Errorf("leaf of entry %d: %w", each.Sequence, err)
		}
		made.sequences = append(made.sequences, each.Sequence)
		made.leaves, made.contents = append(made.leaves, leaf), append(made.contents, each.Content)
		made.accepted = append(made.accepted, each.Entry.Time.Time)
		made.types, made.sources = append(made.types, each.Entry.Type), append(made.sources, each.Entry.Source)
		made.runs = append(made.runs, string(each.Entry.Run))
		made.areas = append(made.areas, optional(string(each.Entry.Area)))
		made.people = append(made.people, optional(string(each.Entry.Principal)))
		made.keys = append(made.keys, optional(each.Key))
	}
	return made, nil
}

// queue adds the statement that inserts the rows.
func (c *columns) queue(batch *pgx.Batch, epoch int) {
	batch.Queue(`INSERT INTO entries
			(epoch, sequence, leaf, accepted, type, source, area, run, principal, idempotency_key)
		SELECT $1, sequence, leaf, accepted, type, source, area, run::uuid, principal, name
		FROM unnest($2::bigint[], $3::bytea[], $4::timestamptz[], $5::text[], $6::text[], $7::text[],
				$8::text[], $9::text[], $10::text[])
			AS placed (sequence, leaf, accepted, type, source, area, run, principal, name)`,
		epoch, c.sequences, c.leaves, c.accepted, c.types, c.sources, c.areas, c.runs, c.people, c.keys)
}

// optional returns nil for an empty text, which the table keeps as an unknown value.
func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
