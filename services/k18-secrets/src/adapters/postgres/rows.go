// The versions as rows.

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	// described are the columns of a version that anybody who manages secrets may see.
	described = `owner, name, version, kind, state, created, created_by, reason_hash, readable_until, expires,
 last_read, evidence_sequence, evidence_hash, destroyed, coalesce(destroyed_by, ''),
 coalesce(destruction_reason_hash, '')`

	versionsOf = "SELECT " + described + `, sealed, reason, destruction_reason FROM secret_version
WHERE owner = $1 AND name = $2 ORDER BY version DESC`
	livingOf = "SELECT " + described + `, sealed, reason, destruction_reason FROM secret_version
WHERE owner = $1 AND name = $2 AND state <> 'destroyed' ORDER BY version DESC`
	overviewOf = "SELECT " + described + `, NULL::jsonb, NULL::jsonb, NULL::jsonb FROM secret_version
WHERE $1 = '' OR owner = $1 ORDER BY owner COLLATE "C", name COLLATE "C", version DESC`

	// keepVersion stores a new version, or what has become of one that is there.
	keepVersion = `INSERT INTO secret_version (owner, name, version, kind, state, created, created_by,
 reason_hash, readable_until, expires, evidence_sequence, evidence_hash, destroyed, destroyed_by,
 destruction_reason_hash, sealed, reason, destruction_reason)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, nullif($14, ''), nullif($15, ''), $16, $17, $18)
ON CONFLICT (owner, name, version) DO UPDATE SET state = excluded.state,
 readable_until = excluded.readable_until, destroyed = excluded.destroyed,
 destroyed_by = excluded.destroyed_by, destruction_reason_hash = excluded.destruction_reason_hash,
 sealed = excluded.sealed, destruction_reason = excluded.destruction_reason`
)

// stored is a version with the secret it belongs to.
type stored struct {
	secrets.Secret
	secrets.Version
}

// storedIn returns the version in a row, which has the columns described and the three that are sealed.
func storedIn(row pgx.CollectableRow) (stored, error) {
	var one stored
	var state, creator, reason, evidence, destroyer, destruction string
	var created time.Time
	var until, expires, lastRead, destroyed *time.Time
	err := row.Scan(&one.Owner, &one.Name, &one.Number, &one.Kind, &state, &created, &creator, &reason,
		&until, &expires, &lastRead, &one.Evidence.Sequence, &evidence, &destroyed, &destroyer, &destruction,
		&one.Sealed, &one.Why.Sealed, &one.WhyDestroyed.Sealed)
	one.State, one.Created, one.CreatedBy = secrets.State(state), wire.At(created), wire.Pseudonym(creator)
	one.ReadableUntil, one.Expires, one.LastRead = moment(until), moment(expires), moment(lastRead)
	one.Destroyed, one.DestroyedBy = moment(destroyed), wire.Pseudonym(destroyer)
	one.Why.Hash, one.WhyDestroyed.Hash = wire.Hash(reason), wire.Hash(destruction)
	one.Evidence.Hash = wire.Hash(evidence)
	return one, err
}

// versions reads the versions of a secret with one of the statements above.
func versions(ctx context.Context, tx pgx.Tx, statement string, secret secrets.Secret) ([]secrets.Version, error) {
	rows, err := tx.Query(ctx, statement, secret.Owner, secret.Name)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (secrets.Version, error) {
		one, err := storedIn(row)
		return one.Version, err
	})
}

// overview reads what people see of the secrets of an owner, or of all.
func overview(ctx context.Context, tx pgx.Tx, owner string) ([]secrets.Meta, error) {
	rows, err := tx.Query(ctx, overviewOf, owner)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, storedIn)
	if err != nil {
		return nil, err
	}
	var found []secrets.Meta
	for _, one := range all {
		if last := len(found) - 1; last >= 0 && found[last].Secret == one.Secret {
			found[last].Versions = append(found[last].Versions, one.Version)
			continue
		}
		found = append(found, secrets.Describe(one.Secret, []secrets.Version{one.Version}))
	}
	return found, nil
}

// keep stores a version as it is now.
func keep(ctx context.Context, tx pgx.Tx, secret secrets.Secret, version secrets.Version) error {
	_, err := tx.Exec(ctx, keepVersion, secret.Owner, secret.Name, version.Number, version.Kind,
		string(version.State), version.Created.Time, string(version.CreatedBy), string(version.Why.Hash),
		orNull(version.ReadableUntil), orNull(version.Expires), version.Evidence.Sequence,
		string(version.Evidence.Hash), orNull(version.Destroyed), string(version.DestroyedBy),
		string(version.WhyDestroyed.Hash), version.Sealed, version.Why.Sealed, version.WhyDestroyed.Sealed)
	return err
}

// moment returns a time that can be missing.
func moment(found *time.Time) wire.Timestamp {
	if found == nil {
		return wire.Timestamp{}
	}
	return wire.At(*found)
}

// orNull returns a time in the form the database takes.
func orNull(at wire.Timestamp) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at.Time
}
