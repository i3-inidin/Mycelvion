// Package postgres keeps what K12 knows in the unit's own database (K12 LLD 2).
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
)

const (
	hashKeyOf = "SELECT sealed FROM hash_key WHERE area = $1 AND year = $2"
	// addHashKey changes nothing when the period has a key, and returns the one that is there then.
	addHashKey = `INSERT INTO hash_key (area, year, sealed) VALUES ($1, $2, $3)
ON CONFLICT (area, year) DO UPDATE SET sealed = hash_key.sealed RETURNING sealed`
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Store is the database of the unit.
type Store struct {
	database *store.Store
}

// New returns the store in a database that has the schema of Migrations.
func New(database *store.Store) *Store {
	return &Store{database}
}

// HashKey returns the sealed key of a period, and false when the period has none yet.
func (s *Store) HashKey(ctx context.Context, period people.Period) (keys.Sealed, bool, error) {
	var key keys.Sealed
	found, err := s.one(ctx, hashKeyOf, []any{string(period.Area), period.Year}, &key)
	return key, found, err
}

// AddHashKey keeps the key of a period that has none yet, and returns the one that counts.
func (s *Store) AddHashKey(ctx context.Context, period people.Period, key keys.Sealed) (keys.Sealed, error) {
	var counts keys.Sealed
	err := s.database.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, addHashKey, string(period.Area), period.Year, key).Scan(&counts)
	})
	return counts, err
}

// one reads the row that a statement finds, and returns false when there is none.
func (s *Store) one(ctx context.Context, statement string, arguments []any, into ...any) (bool, error) {
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, statement, arguments...).Scan(into...)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
