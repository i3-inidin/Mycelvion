// Knowledge spaces, sources and what their connectors report.

package records

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// administration is the name all changes of sources and spaces hold, so that what one of them has
	// checked, e.g. that a name is free, still holds when it writes.
	administration = "administration"

	spaces    = "SELECT id, area, name, data_class, writers, readers, evidence FROM space WHERE area = $1 "
	saveSpace = `INSERT INTO space (area, id, name, data_class, writers, readers, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (area, id) DO UPDATE SET name = excluded.name,
  data_class = excluded.data_class, writers = excluded.writers, readers = excluded.readers,
  evidence = excluded.evidence, changed = now()`

	sources = `SELECT id, area, name, standard, connector, idm, rights_mode, config_ref, settings, mapping_version,
  stopped, changed, evidence FROM source `
	saveSource = `INSERT INTO source (id, area, name, standard, connector, idm, rights_mode, config_ref, settings,
  mapping_version, stopped, evidence) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (id) DO UPDATE SET settings = excluded.settings, mapping_version = excluded.mapping_version,
  stopped = excluded.stopped, evidence = excluded.evidence, changed = now()`

	syncs    = "SELECT id, report, reported FROM sync JOIN source ON id = source WHERE "
	saveSync = `INSERT INTO sync (source, report, reported) VALUES ($1, $2, now())
ON CONFLICT (source) DO UPDATE SET report = excluded.report, reported = excluded.reported`
)

// Administer makes the current change the only one of sources and spaces until it ends.
func (d *Database) Administer(ctx context.Context) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error { return lock(ctx, tx, administration) })
}

// Spaces returns the knowledge spaces of an area by their name.
func (d *Database) Spaces(ctx context.Context, area wire.Area) (found []knowledge.Space, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, spaces+"ORDER BY id", string(area))
		found, err = pgx.CollectRows(rows, readSpace)
		return err
	})
	return found, err
}

// Space returns a knowledge space, or nil.
func (d *Database) Space(ctx context.Context, area wire.Area, id string) (found *knowledge.Space, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, spaces+"AND id = $2", string(area), id)
		found, err = one(pgx.CollectExactlyOneRow(rows, readSpace))
		return err
	})
	return found, err
}

// SaveSpace creates or replaces a knowledge space.
func (d *Database) SaveSpace(ctx context.Context, space knowledge.Space) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveSpace, string(space.Area), space.ID, space.Name, space.DataClass,
			list(space.Writers), list(space.Readers), space.Evidence.Form())
		return err
	})
}

// Sources returns the sources of an area by their name.
func (d *Database) Sources(ctx context.Context, area wire.Area) (found []knowledge.Source, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, sources+"WHERE area = $1 ORDER BY name", string(area))
		found, err = pgx.CollectRows(rows, readSource)
		return err
	})
	return found, err
}

// Source returns a source, or nil.
func (d *Database) Source(ctx context.Context, id wire.ID) (*knowledge.Source, error) {
	return d.source(ctx, "WHERE id = $1", string(id))
}

// SourceNamed returns the source of an area with a name, or nil.
func (d *Database) SourceNamed(ctx context.Context, area wire.Area, name string) (*knowledge.Source, error) {
	return d.source(ctx, "WHERE area = $1 AND name = $2", string(area), name)
}

// SourceOf returns the source a connector delivers for, or nil.
func (d *Database) SourceOf(ctx context.Context, connector string) (*knowledge.Source, error) {
	return d.source(ctx, "WHERE connector = $1", connector)
}

// source returns the one source that a condition finds, or nil.
func (d *Database) source(ctx context.Context, where string, arguments ...any) (found *knowledge.Source, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, sources+where, arguments...)
		found, err = one(pgx.CollectExactlyOneRow(rows, readSource))
		return err
	})
	return found, err
}

// SaveSource creates a source, or changes what can change about it.
func (d *Database) SaveSource(ctx context.Context, source knowledge.Source) error {
	settings, err := json.Marshal(source.Settings, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("settings of a source: %w", err)
	}
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveSource, string(source.ID), string(source.Area), source.Name, source.Standard,
			source.Connector, source.IDM, string(source.Mode), source.ConfigRef, settings, source.MappingVersion,
			source.Stopped, source.Evidence.Form())
		return err
	})
}

// Syncs returns what the connectors of an area reported last, by source. A source without a report is
// missing.
func (d *Database) Syncs(ctx context.Context, area wire.Area) (map[wire.ID]knowledge.Sync, error) {
	return d.syncs(ctx, "area = $1", string(area))
}

// Sync returns what the connector of a source reported last; before the first report it is empty.
func (d *Database) Sync(ctx context.Context, source wire.ID) (knowledge.Sync, error) {
	found, err := d.syncs(ctx, "id = $1", string(source))
	return found[source], err
}

// syncs returns the reports of the sources that a condition finds.
func (d *Database) syncs(ctx context.Context, where, argument string) (map[wire.ID]knowledge.Sync, error) {
	found := map[wire.ID]knowledge.Sync{}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, syncs+where, argument)
		var id wire.ID
		var report []byte
		var sync knowledge.Sync
		_, err := pgx.ForEachRow(rows, []any{&id, &report, &sync.Reported}, func() error {
			read := knowledge.Sync{Reported: sync.Reported}
			if err := json.Unmarshal(report, &read); err != nil {
				return fmt.Errorf("report of a connector: %w", err)
			}
			found[id] = read
			return nil
		})
		return err
	})
	return found, err
}

// SaveSync replaces what the connector of a source reported.
func (d *Database) SaveSync(ctx context.Context, source wire.ID, sync knowledge.Sync) error {
	report, err := json.Marshal(sync)
	if err != nil {
		return fmt.Errorf("report of a connector: %w", err)
	}
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveSync, string(source), report)
		return err
	})
}

// readSpace reads a row of the query spaces.
func readSpace(row pgx.CollectableRow) (space knowledge.Space, err error) {
	var evidence string
	err = row.Scan(&space.ID, &space.Area, &space.Name, &space.DataClass, &space.Writers, &space.Readers, &evidence)
	if err != nil {
		return space, err
	}
	space.Evidence, err = wire.ParseEvidenceRef(evidence)
	return space, err
}

// readSource reads a row of the query sources.
func readSource(row pgx.CollectableRow) (source knowledge.Source, err error) {
	var settings []byte
	var evidence string
	err = row.Scan(&source.ID, &source.Area, &source.Name, &source.Standard, &source.Connector, &source.IDM,
		&source.Mode, &source.ConfigRef, &settings, &source.MappingVersion, &source.Stopped, &source.Changed,
		&evidence)
	if err != nil {
		return source, err
	}
	if err := json.Unmarshal(settings, &source.Settings); err != nil {
		return source, fmt.Errorf("settings of a source: %w", err)
	}
	source.Evidence, err = wire.ParseEvidenceRef(evidence)
	return source, err
}

// list returns a list that is never null in the database.
func list(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}
