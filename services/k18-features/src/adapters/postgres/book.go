// Package postgres keeps the switches in the unit's own database (K18 LLD part 2, 3).
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	lockPosition  = "SELECT catalogue_version, known_features, compared FROM switchboard FOR UPDATE"
	movePosition  = "UPDATE switchboard SET catalogue_version = $1, known_features = $2, compared = $3"
	newestVersion = "SELECT coalesce(max(version), 0) FROM switch_change"
	isStored      = "SELECT EXISTS (SELECT FROM switch_change WHERE evidence_hash = $1)"
	changedLater  = `SELECT kind, ARRAY(SELECT area FROM switch_state WHERE version = change.version)
FROM switch_change change WHERE feature = $1 AND version >= $2`
	insertChange = `INSERT INTO switch_change
(version, evidence_sequence, evidence_hash, kind, feature, changed, warning_hash, jurisdictions,
 changed_by, confirmed_by, reason_hash, reason)
VALUES ($1, $2, $3, $4, $5, $6, nullif($7, ''), $8, nullif($9, ''), nullif($10, ''), nullif($11, ''), $12)`
	insertStates = "INSERT INTO switch_state (version, feature, state, area) SELECT $1, $2, $3, unnest($4::text[])"
	// newestStates finds the state of some features in every area where somebody has switched them.
	newestStates = `SELECT DISTINCT ON (feature, area) feature, area, state
FROM switch_state WHERE feature = ANY ($1) ORDER BY feature, area, version DESC`
)

// Announcer keeps the event of a change until it is published, in the transaction of the change.
type Announcer interface {
	Announce(ctx context.Context, tx pgx.Tx, change switches.Change) error
}

// Switches is the database of the switches. It implements switches.Books, switches.Archive and api.States.
type Switches struct {
	store     *store.Store
	announcer Announcer
	// turn holds the one change at a time. The others wait here and not with a connection of their own,
	// so that readers always find one.
	turn chan struct{}
}

// Open connects the unit with its database and brings the schema to this version.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "")
}

// New returns the switches in a database.
func New(database *store.Store, announcer Announcer) *Switches {
	return &Switches{store: database, announcer: announcer, turn: make(chan struct{}, 1)}
}

// States returns the state of some features in every area where somebody has switched them.
func (s *Switches) States(ctx context.Context, features []string) (switches.Snapshot, error) {
	var found switches.Snapshot
	err := s.store.Read(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, newestVersion).Scan(&found.Version); err != nil {
			return err
		}
		read, err := states(ctx, tx, features)
		found.Switches = read
		return err
	})
	return found, err
}

// Open implements switches.Books. The lock on the position also holds for other instances of the unit.
func (s *Switches) Open(ctx context.Context, work func(book switches.Book) error) error {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return fmt.Errorf("wait for the change before this one: %w", ctx.Err())
	}
	return s.store.Write(ctx, func(tx pgx.Tx) error { return work(&book{tx, s.announcer}) })
}

// book is the database inside of one change. It implements switches.Book.
type book struct {
	tx        pgx.Tx
	announcer Announcer
}

// Position implements switches.Book. The number of the newest change is read when the lock is there,
// because a statement does not see what was stored while it waited for one.
func (b *book) Position(ctx context.Context) (switches.Position, error) {
	var found switches.Position
	err := b.tx.QueryRow(ctx, lockPosition).Scan(&found.Catalogue, &found.Known, &found.Compared)
	if err != nil {
		return found, err
	}
	err = b.tx.QueryRow(ctx, newestVersion).Scan(&found.Version)
	return found, err
}

// Move implements switches.Book.
func (b *book) Move(ctx context.Context, to switches.Position) error {
	changed, err := b.tx.Exec(ctx, movePosition, to.Catalogue, to.Known, to.Compared)
	if err == nil && changed.RowsAffected() != 1 {
		err = errors.New("the switchboard has no position")
	}
	return err
}

// Has implements switches.Book.
func (b *book) Has(ctx context.Context, entry wire.Hash) (bool, error) {
	var stored bool
	err := b.tx.QueryRow(ctx, isStored, string(entry)).Scan(&stored)
	return stored, err
}

// Later implements switches.Book.
func (b *book) Later(ctx context.Context, feature string, version int64) ([]switches.Change, error) {
	rows, err := b.tx.Query(ctx, changedLater, feature, version)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (switches.Change, error) {
		var kind string
		var areas []string
		err := row.Scan(&kind, &areas)
		found := switches.Change{Entry: switches.Entry{Feature: feature, Kind: switches.Kind(kind)}}
		for _, area := range areas {
			found.Areas = append(found.Areas, wire.Area(area))
		}
		return found, err
	})
}

// Keep implements switches.Book.
func (b *book) Keep(ctx context.Context, change switches.Change) error {
	_, err := b.tx.Exec(ctx, insertChange, change.StateVersion, change.Evidence.Sequence,
		string(change.Evidence.Hash), string(change.Kind), change.Feature, change.Time.Time,
		string(change.WarningHash), change.Jurisdictions,
		string(change.Person), string(change.Second), string(change.ReasonHash), change.Reason.Sealed)
	if err != nil {
		return err
	}
	_, err = b.tx.Exec(ctx, insertStates,
		change.StateVersion, change.Feature, string(change.Kind.State()), texts(change.Areas))
	if err != nil || change.Kind == switches.Activated && len(change.Areas) == 0 {
		return err
	}
	return b.announcer.Announce(ctx, b.tx, change)
}

// AreasWith implements switches.Book.
func (b *book) AreasWith(ctx context.Context, feature string) ([]wire.Area, error) {
	found, err := states(ctx, b.tx, []string{feature})
	if err != nil {
		return nil, err
	}
	var areas []wire.Area
	for _, one := range found {
		if one.State == switches.On {
			areas = append(areas, one.Area)
		}
	}
	return areas, nil
}

// states reads the newest state of some features in every area.
func states(ctx context.Context, tx pgx.Tx, features []string) ([]switches.Switch, error) {
	rows, err := tx.Query(ctx, newestStates, features)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (switches.Switch, error) {
		var feature, area, state string
		err := row.Scan(&feature, &area, &state)
		return switches.Switch{Feature: feature, Area: wire.Area(area), State: switches.State(state)}, err
	})
}
