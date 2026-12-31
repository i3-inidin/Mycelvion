// Versions in the database.

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// The statements about versions.
const (
	versionColumns = `entry, major, minor, patch, manifest, manifest_hash, note, origin, test_run, created, created_by`
	versionByID    = "SELECT " + versionColumns + ` FROM version
WHERE entry = $1 AND major = $2 AND minor = $3 AND patch = $4`

	versionsBelow = "SELECT " + versionColumns + ` FROM version
WHERE entry = $1 AND (major, minor, patch) < ($2, $3, $4)
ORDER BY major DESC, minor DESC, patch DESC LIMIT $5`

	versionBefore = "SELECT " + versionColumns + ` FROM version
WHERE entry = $1 AND major = $2 AND minor = $3 AND patch < $4
ORDER BY patch DESC LIMIT 1`

	// claimNamespace lets one change at a time decide about a namespace.
	claimNamespace = "SELECT pg_advisory_xact_lock(hashtextextended('namespace ' || $1::text, 0))"
	namespaceTaken = `SELECT EXISTS (
  SELECT FROM entry JOIN admission ON admission.entry = entry.id JOIN version USING (entry, major, minor, patch)
  WHERE kind = 'app' AND entry.id <> $2 AND admission.state IN ('admitted', 'suspended', 'revalidation')
    AND manifest::jsonb #>> '{package,namespace}' = $1)`

	addVersion = "INSERT INTO version (" + versionColumns + ") VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)"
)

// versionOf reads a version from its row.
func versionOf(row pgx.CollectableRow) (registry.Version, error) {
	var found registry.Version
	var manifest string
	var created time.Time
	err := row.Scan(&found.Entry, &found.Number.Major, &found.Number.Minor, &found.Number.Patch, &manifest,
		&found.Hash, &found.Note, &found.Origin, &found.TestRun, &created, &found.CreatedBy)
	found.Manifest, found.Created = jsontext.Value(manifest), wire.At(created)
	return found, err
}

// readVersion returns a version of an entry, or nil.
func readVersion(
	ctx context.Context, tx pgx.Tx, entry wire.ID, number registry.Number,
) (*registry.Version, error) {
	return one(ctx, tx, versionOf, versionByID, string(entry), number.Major, number.Minor, number.Patch)
}

// Version implements registry.Records.
func (r *Registry) Version(ctx context.Context, entry wire.ID, number registry.Number) (*registry.Version, error) {
	var found *registry.Version
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = readVersion(ctx, tx, entry, number)
		return err
	})
	return found, err
}

// Version implements registry.Book.
func (b *book) Version(ctx context.Context, entry wire.ID, number registry.Number) (*registry.Version, error) {
	return readVersion(ctx, b.tx, entry, number)
}

// Versions implements registry.Records.
func (r *Registry) Versions(
	ctx context.Context, entry wire.ID, below registry.Number, limit int,
) ([]registry.Version, error) {
	var found []registry.Version
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, versionOf, versionsBelow, string(entry), below.Major, below.Minor, below.Patch, limit)
		return err
	})
	return found, err
}

// AddVersion implements registry.Book.
func (b *book) AddVersion(ctx context.Context, entry registry.Entry, version registry.Version) error {
	number := version.Number
	_, err := b.tx.Exec(ctx, addVersion, string(entry.ID), number.Major, number.Minor, number.Patch,
		string(version.Manifest), string(version.Hash), version.Note, string(version.Origin),
		string(version.TestRun), version.Created.Time, string(version.CreatedBy))
	if store.Repeats(err, "version_pkey") {
		return registry.Exists()
	}
	if err != nil {
		return err
	}
	return b.journal.Version(ctx, b.tx, entry, version)
}

// Before implements registry.Book.
func (b *book) Before(ctx context.Context, entry wire.ID, number registry.Number) (*registry.Version, error) {
	return one(ctx, b.tx, versionOf, versionBefore, string(entry), number.Major, number.Minor, number.Patch)
}

// NamespaceTaken implements registry.Book.
func (b *book) NamespaceTaken(ctx context.Context, namespace string, entry wire.ID) (bool, error) {
	if _, err := b.tx.Exec(ctx, claimNamespace, namespace); err != nil {
		return false, err
	}
	var taken bool
	err := b.tx.QueryRow(ctx, namespaceTaken, namespace, string(entry)).Scan(&taken)
	return taken, err
}
