// Finding entries by what they say (K13 LLD 5.1).

package index

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// Search returns the places of the entries that a query selects among the first ones, up to a size,
// in order.
func (i *Index) Search(ctx context.Context, size uint64, query chain.Query) ([]chain.Place, error) {
	where := i.conditions(size, query)
	statement := "SELECT sequence, leaf, accepted FROM entries WHERE " + strings.Join(where.texts, " AND ") +
		" ORDER BY sequence LIMIT " + where.value(query.Limit)
	var found []chain.Place
	err := i.store.Read(ctx, func(tx pgx.Tx) error {
		if err := i.complete(ctx, tx, size); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, statement, where.values...)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (chain.Place, error) {
			var sequence uint64
			var leaf []byte
			var accepted time.Time
			err := row.Scan(&sequence, &leaf, &accepted)
			return chain.Place{Sequence: sequence, Leaf: entry.Hash(leaf), Time: wire.At(accepted)}, err
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("search entries: %w", err)
	}
	return found, nil
}

// complete returns an error when the index lacks entries below a size. The last one stands for all of
// them, because Reserve and Restore leave no gap.
func (i *Index) complete(ctx context.Context, tx pgx.Tx, size uint64) error {
	if size == 0 {
		return nil
	}
	var there bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM entries WHERE epoch = $1 AND sequence = $2)",
		i.epoch, size-1).Scan(&there)
	if err != nil {
		return err
	}
	if !there {
		return fmt.Errorf("entry %d: %w", size-1, chain.ErrIncomplete)
	}
	return nil
}

// conditions returns the conditions of a query. Only those that are asked for are there, so that the
// database can plan for them.
func (i *Index) conditions(size uint64, query chain.Query) *conditions {
	made := &conditions{}
	made.add("epoch = ", i.epoch)
	made.add("sequence >= ", query.First)
	made.add("sequence < ", size)
	for _, each := range [...]struct{ column, value string }{
		{"source", query.Source}, {"run", string(query.Run)}, {"type", query.Type}, {"area", string(query.Area)},
	} {
		if each.value != "" {
			made.add(each.column+" = ", each.value)
		}
	}
	if !query.From.IsZero() {
		made.add("accepted >= ", query.From.Time)
	}
	if !query.To.IsZero() {
		made.add("accepted < ", query.To.Time)
	}
	return made
}

// conditions are the parts of a statement with the values they refer to. Text from a query is always
// a value and never a part of the statement.
type conditions struct {
	texts  []string
	values []any
}

// add adds a condition that ends with a value.
func (c *conditions) add(text string, value any) {
	c.texts = append(c.texts, text+c.value(value))
}

// value adds a value and returns the reference to it.
func (c *conditions) value(value any) string {
	c.values = append(c.values, value)
	return fmt.Sprintf("$%d", len(c.values))
}
