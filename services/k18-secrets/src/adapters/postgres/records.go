// Package postgres keeps the secrets in the unit's own database (K18 LLD part 3, 2).
package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	// lockUse and lockChange hold a secret by its name until the transaction ends: many can use it at a
	// time, but nobody while somebody changes it. The locks also hold for other instances of the unit.
	lockUse    = "SELECT pg_advisory_xact_lock_shared(hashtextextended($1, 0))"
	lockChange = "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))"

	noteRead = `UPDATE secret_version SET last_read = greatest(last_read, $4)
WHERE owner = $1 AND name = $2 AND version = $3`
)

// Announcer keeps the event of a change until it is published, in the transaction of the change.
type Announcer interface {
	Announce(ctx context.Context, tx pgx.Tx, news secrets.News) error
}

// Records is the database of the secrets. It implements secrets.Records and secrets.Agenda.
type Records struct {
	store     *store.Store
	announcer Announcer
}

// Open connects the unit with its database and brings the schema to this version.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "")
}

// New returns the secrets in a database.
func New(database *store.Store, announcer Announcer) *Records {
	return &Records{database, announcer}
}

// All implements secrets.Records.
func (r *Records) All(ctx context.Context, owner string) ([]secrets.Meta, error) {
	var found []secrets.Meta
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = overview(ctx, tx, owner)
		return err
	})
	return found, err
}

// Versions implements secrets.Records.
func (r *Records) Versions(ctx context.Context, secret secrets.Secret) ([]secrets.Version, error) {
	var found []secrets.Version
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = versions(ctx, tx, versionsOf, secret)
		return err
	})
	return found, err
}

// Use implements secrets.Records.
func (r *Records) Use(
	ctx context.Context, secret secrets.Secret, work func(living []secrets.Version) (int, error),
) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockUse, secret.ID()); err != nil {
			return err
		}
		living, err := versions(ctx, tx, livingOf, secret)
		if err != nil {
			return err
		}
		read, err := work(living)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, noteRead, secret.Owner, secret.Name, read, time.Now())
		return err
	})
}

// Change implements secrets.Records.
func (r *Records) Change(ctx context.Context, secret secrets.Secret, work func(book secrets.Book) error) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockChange, secret.ID()); err != nil {
			return err
		}
		return work(&book{tx, secret, r.announcer})
	})
}

// book is one secret inside of a change. It implements secrets.Book.
type book struct {
	tx        pgx.Tx
	secret    secrets.Secret
	announcer Announcer
}

// Versions implements secrets.Book.
func (b *book) Versions(ctx context.Context) ([]secrets.Version, error) {
	return versions(ctx, b.tx, versionsOf, b.secret)
}

// Keep implements secrets.Book.
func (b *book) Keep(ctx context.Context, version secrets.Version) error {
	return keep(ctx, b.tx, b.secret, version)
}

// Announce implements secrets.Book.
func (b *book) Announce(ctx context.Context, news secrets.News) error {
	return b.announcer.Announce(ctx, b.tx, news)
}
