// Tables of the personal stores. Nothing here can open an entry (K12 LLD 2.3).

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/entries"
)

const (
	personalStore   = "SELECT key, wrapped FROM personal.store WHERE person = $1"
	personalEntries = "SELECT id::text, request, sealed FROM personal.entry WHERE person = $1"
	addStore        = "INSERT INTO personal.store (person, key, wrapped) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING"
	// lockStore lets the entries of a person come one after the other, so that the limit holds.
	lockStore = "SELECT person FROM personal.store WHERE person = $1 FOR UPDATE"
	addEntry  = `INSERT INTO personal.entry (id, person, request, sealed) VALUES ($1, $2, $3, $4)
ON CONFLICT ON CONSTRAINT entry_once DO NOTHING`
	countEntries = "SELECT count(*) FROM personal.entry WHERE person = $1"
	changeEntry  = "UPDATE personal.entry SET sealed = $3 WHERE person = $1 AND id = $2"
	deleteEntry  = "DELETE FROM personal.entry WHERE person = $1 AND id = $2"
	deleteLost   = "DELETE FROM personal.store WHERE person = $1 AND key = $2"
)

// Personal returns the store of a person, and false when they have none.
func (s *Store) Personal(ctx context.Context, person wire.Pseudonym) (found entries.Store, known bool, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, personalStore, string(person))
		if err != nil {
			return err
		}
		stores, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (store entries.Store, err error) {
			return store, row.Scan(&store.Key, &store.Wrapped)
		})
		if err != nil || len(stores) == 0 {
			return err
		}
		found, known = stores[0], true
		if rows, err = tx.Query(ctx, personalEntries, string(person)); err != nil {
			return err
		}
		found.Entries, err = pgx.CollectRows(rows, pgx.RowToStructByPos[entries.Kept])
		return err
	})
	return found, known, err
}

// AddPersonal keeps the wrapped key of a person. If there is one already, that one stays.
func (s *Store) AddPersonal(ctx context.Context, person wire.Pseudonym, key wire.KeyRef, wrapped []byte) error {
	_, err := s.changes(ctx, addStore, string(person), string(key), wrapped)
	return err
}

// AddEntry keeps an entry; false means that there is one for the same request.
func (s *Store) AddEntry(ctx context.Context, person wire.Pseudonym, kept entries.Kept) (added bool, err error) {
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		var locked string
		if err := tx.QueryRow(ctx, lockStore, string(person)).Scan(&locked); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, addEntry, string(kept.ID), string(person), kept.Request, kept.Sealed)
		if err != nil {
			return err
		}
		added = done.RowsAffected() > 0
		var number int
		if err := tx.QueryRow(ctx, countEntries, string(person)).Scan(&number); err != nil {
			return err
		}
		if number > entries.Most {
			return entries.ErrFull
		}
		return nil
	})
	return added && err == nil, err
}

// ChangeEntry replaces what is sealed of an entry; false means that the person has no such entry.
func (s *Store) ChangeEntry(
	ctx context.Context, person wire.Pseudonym, id wire.ID, sealed []byte,
) (bool, error) {
	return s.changes(ctx, changeEntry, string(person), string(id), sealed)
}

// DeleteEntry deletes an entry; false means that the person has no such entry.
func (s *Store) DeleteEntry(ctx context.Context, person wire.Pseudonym, id wire.ID) (bool, error) {
	return s.changes(ctx, deleteEntry, string(person), string(id))
}

// DeleteLost deletes the store of a person whose key nobody can use any more.
func (s *Store) DeleteLost(ctx context.Context, person wire.Pseudonym, key wire.KeyRef) error {
	_, err := s.changes(ctx, deleteLost, string(person), string(key))
	return err
}

// changes runs a statement on one row and tells whether it has changed something.
func (s *Store) changes(ctx context.Context, statement string, arguments ...any) (changed bool, err error) {
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, statement, arguments...)
		changed = done.RowsAffected() > 0
		return err
	})
	return changed && err == nil, err
}
