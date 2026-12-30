// The schema of a database: numbered SQL files that each run once.

package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// migrationLock keeps instances that start at the same time from changing the schema together.
const migrationLock = 0x6d796365

// ErrSchema is wrapped when program and database do not fit together.
var ErrSchema = errors.New("schema of the database")

var filePattern = regexp.MustCompile(`^([0-9]{4})_[a-z0-9_]+\.sql$`)

//go:embed migrations/*.sql
var own embed.FS

// Part is a library with tables of its own in the database of a unit, e.g. libs/go-privacy. Its files
// are numbered and run once, like those of the unit, and before them. A unit names it as an Option.
type Part struct {
	// Name says in the database whose files have run, so it stays the same.
	Name  string
	Files fs.FS
}

func (p Part) set(opened *Store) { opened.parts = append(opened.parts, p) }

// migration is one file.
type migration struct {
	number int
	name   string
	hash   string
	text   string
}

// sources returns everything with files, in the order in which they run: this library, other ones and
// the unit.
func sources(files fs.FS, parts []Part) ([]Part, error) {
	library, err := fs.Sub(own, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	all := append([]Part{{"store", library}}, parts...)
	if files != nil {
		all = append(all, Part{"unit", files})
	}
	names := map[string]bool{}
	for _, each := range all {
		if each.Name == "" || names[each.Name] {
			return nil, fmt.Errorf("%w: two parts with the name %.40q", ErrSchema, each.Name)
		}
		names[each.Name] = true
	}
	return all, nil
}

// migrate runs the files that the database does not have yet.
func (s *Store) migrate(ctx context.Context, files fs.FS) error {
	all, err := sources(files, s.parts)
	if err != nil {
		return err
	}
	connection, err := s.pool.Acquire(ctx)
	if err != nil {
		return s.explain(err)
	}
	defer connection.Release()
	if _, err := connection.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLock); err != nil {
		return s.explain(err)
	}
	defer func() {
		// The lock ends with the connection at the latest.
		_, _ = connection.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrationLock)
	}()
	if _, err := connection.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_version (
		source text NOT NULL, number integer NOT NULL, name text NOT NULL, hash text NOT NULL,
		applied timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (source, number))`); err != nil {
		return s.explain(err)
	}
	for _, each := range all {
		if err := s.apply(ctx, connection.Conn(), each.Name, each.Files); err != nil {
			return err
		}
	}
	return nil
}

// apply runs the files of one source in the order of their numbers, each in its own transaction.
func (s *Store) apply(ctx context.Context, connection *pgx.Conn, source string, files fs.FS) error {
	wanted, err := read(files)
	if err != nil {
		return err
	}
	rows, err := connection.Query(ctx, "SELECT number, hash FROM schema_version WHERE source = $1", source)
	if err != nil {
		return s.explain(err)
	}
	applied := map[int]string{}
	var number int
	var hash string
	if _, err := pgx.ForEachRow(rows, []any{&number, &hash}, func() error {
		applied[number] = hash
		return nil
	}); err != nil {
		return s.explain(err)
	}
	if len(applied) > len(wanted) {
		return fmt.Errorf("%w: %d steps of %s, but the program knows %d; it is older than the database",
			ErrSchema, len(applied), source, len(wanted))
	}
	for _, each := range wanted {
		if known, done := applied[each.number]; done {
			if known != each.hash {
				return fmt.Errorf("%w: %s was changed after it ran", ErrSchema, each.name)
			}
			continue
		}
		err := pgx.BeginFunc(ctx, connection, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, each.text); err != nil {
				return fmt.Errorf("%w: %s: %w", ErrSchema, each.name, err)
			}
			_, err := tx.Exec(ctx, "INSERT INTO schema_version (source, number, name, hash) VALUES ($1, $2, $3, $4)",
				source, each.number, each.name, each.hash)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// read returns the files in the order of their numbers, which start at one and have no gaps.
func read(files fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	migrations := make([]migration, 0, len(entries))
	for _, entry := range entries {
		match := filePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("%w: %.80q is not named like 0001_first_step.sql", ErrSchema, entry.Name())
		}
		text, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration: %w", err)
		}
		number, err := strconv.Atoi(match[1])
		if err != nil || number != len(migrations)+1 {
			return nil, fmt.Errorf("%w: %s comes after step %d", ErrSchema, entry.Name(), len(migrations))
		}
		sum := sha256.Sum256(text)
		migrations = append(migrations, migration{number, entry.Name(), hex.EncodeToString(sum[:]), string(text)})
	}
	return migrations, nil
}
