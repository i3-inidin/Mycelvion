// Entries in the database.

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// The statements about entries. What can never change is not among what an update writes.
const (
	entryColumns = "id, kind, subject, name, area, owner, responsible, purpose, risk_class, cost_ref, state, created"
	entryByID    = "SELECT " + entryColumns + " FROM entry WHERE id = $1"
	entriesByID  = "SELECT " + entryColumns + " FROM entry WHERE id = ANY ($1::text[])"
	// lockEntry keeps out every other change of the entry, and of everything that belongs to it.
	lockEntry = entryByID + " FOR UPDATE"

	entriesByFilter = "SELECT " + entryColumns + ` FROM entry
WHERE id > $1::text COLLATE "C" AND ($2::text = '' OR kind = $2) AND ($3::text = '' OR subject = $3)
  AND (cardinality($4::text[]) = 0 OR area = ANY ($4)) AND ($5::text = '' OR owner = $5)
ORDER BY id LIMIT $6`

	saveEntry = "INSERT INTO entry (" + entryColumns + `)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, owner = excluded.owner,
  responsible = excluded.responsible, purpose = excluded.purpose, risk_class = excluded.risk_class,
  cost_ref = excluded.cost_ref, state = excluded.state`
)

// entryOf reads an entry from its row.
func entryOf(row pgx.CollectableRow) (registry.Entry, error) {
	var found registry.Entry
	var created time.Time
	err := row.Scan(&found.ID, &found.Kind, &found.Subject, &found.Name, &found.Area, &found.Owner,
		&found.Responsible, &found.Purpose, &found.Risk, &found.CostRef, &found.State, &created)
	found.Created = wire.At(created)
	return found, err
}

// Entry implements registry.Records.
func (r *Registry) Entry(ctx context.Context, id wire.ID) (*registry.Entry, error) {
	var found *registry.Entry
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, entryOf, entryByID, string(id))
		return err
	})
	return found, err
}

// Entries implements registry.Records.
func (r *Registry) Entries(ctx context.Context, filter registry.Filter) ([]registry.Entry, error) {
	areas := make([]string, len(filter.Areas))
	for index, area := range filter.Areas {
		areas[index] = string(area)
	}
	var found []registry.Entry
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, entryOf, entriesByFilter, string(filter.After), string(filter.Kind),
			filter.Subject, areas, string(filter.Owner), filter.Limit)
		return err
	})
	return found, err
}

// Entry implements registry.Book.
func (b *book) Entry(ctx context.Context, id wire.ID) (*registry.Entry, error) {
	return one(ctx, b.tx, entryOf, lockEntry, string(id))
}

// SaveEntry implements registry.Book.
func (b *book) SaveEntry(ctx context.Context, happened registry.Event, entry registry.Entry) error {
	_, err := b.tx.Exec(ctx, saveEntry, string(entry.ID), string(entry.Kind), entry.Subject, entry.Name,
		string(entry.Area), string(entry.Owner), string(entry.Responsible), entry.Purpose,
		string(entry.Risk), entry.CostRef, string(entry.State), entry.Created.Time)
	if store.Repeats(err, "entry_subject") {
		return registry.Taken()
	}
	if err != nil {
		return err
	}
	return b.journal.Entry(ctx, b.tx, happened, entry)
}
