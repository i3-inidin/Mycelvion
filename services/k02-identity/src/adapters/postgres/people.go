// Package postgres keeps the directory in the unit's own database (K02 LLD 3.2). Its clock is the only
// one that decides whether a token was issued before a cut-off, whichever instance did it.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

//go:embed migrations/*.sql
var migrations embed.FS

// saveTime bounds a change, so that it is visible or gone before the list of revocations relies on
// it (see margin).
const saveTime = 10 * time.Second

// The statements about people. A cut-off lies one second ahead: tokens carry whole seconds, and one
// may be issued while the change is on its way.
const (
	// A manager who has left is none; the reference stays for the case that they come back.
	person = `SELECT pseudonym, issuer, coalesce(subject, ''), state, source, areas,
  coalesce(names_key, ''), names_wrapped, names, user_index, names_fingerprint,
  coalesce((SELECT m.pseudonym FROM person m
    WHERE m.pseudonym = person.manager AND m.state IN ('active', 'suspended')), ''),
  revoked_before, version, created, updated, clock_timestamp(),
  ARRAY(SELECT group_id FROM membership WHERE person = pseudonym ORDER BY group_id)
FROM person `
	personBySubject   = person + "WHERE issuer = $1 AND subject = $2"
	personByPseudonym = person + "WHERE pseudonym = $1"

	cutOffTime = "date_trunc('milliseconds', clock_timestamp()) + interval '1 second'"

	insertPerson = `INSERT INTO person (pseudonym, issuer, subject, state, source, areas,
  names_key, names_wrapped, names, user_index, manager, revoked_before, version, names_fingerprint)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, nullif($11::text, ''),
  CASE WHEN $12 THEN ` + cutOffTime + ` END, $13::bigint + 1, $14)
RETURNING revoked_before, version, created, updated, clock_timestamp()`

	updatePerson = `UPDATE person SET state = $4, source = $5, areas = $6,
  names_key = $7, names_wrapped = $8, names = $9, user_index = $10, names_fingerprint = $14,
  manager = nullif($11::text, ''),
  revoked_before = CASE WHEN $12 THEN ` + cutOffTime + ` ELSE revoked_before END,
  version = version + 1, updated = now()
WHERE pseudonym = $1 AND issuer = $2 AND subject = $3 AND version = $13
RETURNING revoked_before, version, created, updated, clock_timestamp()`
)

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Directory is the database of the directory. It implements directory.People.
type Directory struct {
	store   *store.Store
	journal *journal.Journal
}

// Open connects the unit with its database and brings the schema to this version, with the tables for the
// requests of people.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "", privacy.Tables())
}

// NewDirectory returns the directory in a database. Every change goes through the journal.
func NewDirectory(database *store.Store, changes *journal.Journal) *Directory {
	return &Directory{store: database, journal: changes}
}

// Find implements directory.People.
func (d *Directory) Find(ctx context.Context, subject directory.Subject) (*directory.Person, error) {
	return d.read(ctx, personBySubject, subject.Issuer, subject.ID)
}

// Get returns the person behind a pseudonym, or nil.
func (d *Directory) Get(ctx context.Context, pseudonym wire.Pseudonym) (*directory.Person, error) {
	return d.read(ctx, personByPseudonym, string(pseudonym))
}

// Now returns the time of the database.
func (d *Directory) Now(ctx context.Context) (now time.Time, err error) {
	err = d.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now)
	})
	return now, err
}

// read returns the person a query finds, or nil.
func (d *Directory) read(ctx context.Context, query string, arguments ...any) (*directory.Person, error) {
	var found directory.Person
	err := d.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = scanPerson(tx.QueryRow(ctx, query, arguments...))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

// scanPerson reads a row of the statement person.
func scanPerson(row pgx.Row) (directory.Person, error) {
	var found directory.Person
	var names directory.SealedNames
	var cutOff *time.Time
	err := row.Scan(
		&found.Pseudonym, &found.Subject.Issuer, &found.Subject.ID, &found.State, &found.Source, &found.Areas,
		&names.Key, &names.Wrapped, &names.Data, &names.Index, &names.Fingerprint, &found.Manager,
		&cutOff, &found.Version, &found.Created, &found.Updated, &found.AsOf, &found.Groups)
	if names.Key != "" {
		found.Names = &names
	}
	if cutOff != nil {
		found.RevokedBefore = *cutOff
	}
	return found, err
}

// Save implements directory.People. The change, the cut-off of tokens and the records for the
// evidence chain are one transaction.
func (d *Directory) Save(ctx context.Context, change directory.Change) (*directory.Person, error) {
	if err := d.journal.Ready(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, saveTime)
	defer cancel()
	saved := change.After
	err := d.store.Write(ctx, func(tx pgx.Tx) error {
		if err := savePerson(ctx, tx, change, &saved); err != nil {
			return err
		}
		if err := saveGroups(ctx, tx, change); err != nil {
			return err
		}
		if change.CutsOff() {
			cut := directory.CutOff{Kind: "principal", ID: string(saved.Pseudonym), RevokedBefore: saved.RevokedBefore}
			if err := saveCutOff(ctx, tx, cut); err != nil {
				return err
			}
		}
		for _, record := range journal.OfPerson(change, saved) {
			if err := d.journal.Put(ctx, tx, record); err != nil {
				return err
			}
		}
		if change.Before == nil {
			return nil
		}
		return d.follow(ctx, tx, saved)
	})
	if store.Repeats(err, "person_subject") {
		return nil, directory.ErrMeanwhile
	}
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

// savePerson writes the row of a person and completes what only the database knows. The row must
// still be as the change found it.
func savePerson(ctx context.Context, tx pgx.Tx, change directory.Change, saved *directory.Person) error {
	statement, version := insertPerson, int64(0)
	if change.Before != nil {
		statement, version = updatePerson, change.Before.Version
	}
	var cutOff *time.Time
	err := tx.QueryRow(ctx, statement,
		string(saved.Pseudonym), saved.Subject.Issuer, saved.Subject.ID, string(saved.State), string(saved.Source),
		list(saved.Areas), string(saved.Names.Key), saved.Names.Wrapped, saved.Names.Data, saved.Names.Index,
		string(saved.Manager), change.CutsOff(), version, saved.Names.Fingerprint,
	).Scan(&cutOff, &saved.Version, &saved.Created, &saved.Updated, &saved.AsOf)
	if errors.Is(err, pgx.ErrNoRows) {
		return directory.ErrMeanwhile
	}
	if cutOff != nil {
		saved.RevokedBefore = *cutOff
	}
	return err
}

// saveGroups brings the memberships of a person to the groups of the change.
func saveGroups(ctx context.Context, tx pgx.Tx, change directory.Change) error {
	if change.Before != nil && slices.Equal(change.Before.Groups, change.After.Groups) {
		return nil
	}
	pseudonym, groups := string(change.After.Pseudonym), list(change.After.Groups)
	_, err := tx.Exec(ctx, "DELETE FROM membership WHERE person = $1 AND group_id <> ALL ($2)", pseudonym, groups)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO membership (person, group_id, source)
SELECT $1, unnest($2::text[]), $3 ON CONFLICT (person, group_id) DO NOTHING`,
		pseudonym, groups, string(change.Source))
	return err
}

// list returns values as an array of the database; without values it is empty and not null.
func list[T ~string](values []T) []string {
	texts := make([]string, len(values))
	for index, value := range values {
		texts[index] = string(value)
	}
	return texts
}
