// How the IDM finds its people here (K02 LLD 6.1), K09 those whom a source names (3.1), and K01 and K07
// those who belong to a group (3.6).

package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// The people of an issuer who have not left.
const (
	present       = "WHERE issuer = $1 AND state IN ('active', 'suspended')"
	countPeople   = "SELECT count(*) FROM person " + present
	listPeople    = person + present + " ORDER BY pseudonym OFFSET $2 LIMIT $3"
	peopleByIndex = person + present + " AND user_index = $2 ORDER BY pseudonym"
	// Who was erased has no subject any more.
	knownPeople = "SELECT subject, pseudonym FROM person WHERE issuer = $1 AND subject = ANY ($2)"

	membersOf = `SELECT DISTINCT pseudonym COLLATE "C" AS member FROM person
  JOIN membership ON person = pseudonym
  JOIN unnest($1::text[], $2::text[]) AS place (idm, id) ON id = group_id AND idm IN ('', issuer)
WHERE state = 'active' AND $3 = ANY (areas) AND pseudonym > $4::text COLLATE "C"
ORDER BY member LIMIT $5`
)

// userIndex is the name of the only search index.
const userIndex = "user_name"

// Indexed implements directory.People.
func (d *Directory) Indexed(ctx context.Context, issuer string, index []byte) (found []directory.Person, err error) {
	err = d.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = people(ctx, tx, peopleByIndex, issuer, index)
		return err
	})
	return found, err
}

// List implements directory.People.
func (d *Directory) List(
	ctx context.Context, issuer string, page directory.Page,
) (found []directory.Person, total int, err error) {
	err = d.store.Read(ctx, func(tx pgx.Tx) (err error) {
		if err := tx.QueryRow(ctx, countPeople, issuer).Scan(&total); err != nil {
			return err
		}
		found, err = people(ctx, tx, listPeople, issuer, page.Skip, page.Limit)
		return err
	})
	return found, total, err
}

// Known implements api.Known.
func (d *Directory) Known(
	ctx context.Context, issuer string, subjects []string,
) (map[string]wire.Pseudonym, error) {
	known := map[string]wire.Pseudonym{}
	err := d.store.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, knownPeople, issuer, subjects)
		if err != nil {
			return err
		}
		var subject, pseudonym string
		_, err = pgx.ForEachRow(rows, []any{&subject, &pseudonym}, func() error {
			known[subject] = wire.Pseudonym(pseudonym)
			return nil
		})
		return err
	})
	return known, err
}

// Members implements api.Members.
func (d *Directory) Members(
	ctx context.Context, places []directory.Place, area wire.Area, after string, limit int,
) (members []wire.Pseudonym, err error) {
	issuers, groups := make([]string, len(places)), make([]string, len(places))
	for index, place := range places {
		issuers[index], groups[index] = place.Issuer, place.Group
	}
	err = d.store.Read(ctx, func(tx pgx.Tx) (err error) {
		members, err = all(ctx, tx, pgx.RowTo[wire.Pseudonym], membersOf, issuers, groups, string(area), after, limit)
		return err
	})
	return members, err
}

// people returns everybody whom a query finds.
func people(ctx context.Context, tx pgx.Tx, query string, arguments ...any) ([]directory.Person, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (directory.Person, error) { return scanPerson(row) })
}

// IndexKey keeps the wrapped key of the search index. It implements names.IndexKey.
type IndexKey struct{ store *store.Store }

// NewIndexKey returns the key in a database.
func NewIndexKey(database *store.Store) *IndexKey {
	return &IndexKey{store: database}
}

// Load implements names.IndexKey.
func (k *IndexKey) Load(ctx context.Context) (key wire.KeyRef, wrapped []byte, err error) {
	err = k.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT key, wrapped FROM index_key WHERE name = $1", userIndex).Scan(&key, &wrapped)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	return key, wrapped, err
}

// Store implements names.IndexKey.
func (k *IndexKey) Store(ctx context.Context, key wire.KeyRef, wrapped []byte) error {
	return k.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			"INSERT INTO index_key (name, key, wrapped) VALUES ($1, $2, $3) ON CONFLICT (name) DO NOTHING",
			userIndex, string(key), wrapped)
		return err
	})
}
