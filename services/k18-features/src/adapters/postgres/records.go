// The changes as people see them, with who made them and why.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// changesOf finds every change of some features in some areas, the newest first.
const changesOf = `SELECT feature, area, state.state, version, changed, coalesce(changed_by, ''),
 coalesce(confirmed_by, ''), coalesce(reason_hash, ''), reason, jurisdictions, coalesce(warning_hash, ''),
 evidence_sequence, evidence_hash
FROM switch_state state JOIN switch_change USING (feature, version)
WHERE feature = ANY ($1) AND area = ANY ($2) ORDER BY version DESC`

// Records implements switches.Archive.
func (s *Switches) Records(ctx context.Context, features []string, areas []wire.Area) ([]switches.Record, error) {
	var found []switches.Record
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = records(ctx, tx, features, areas)
		return err
	})
	return found, err
}

// Records implements switches.Archive inside of a change.
func (b *book) Records(ctx context.Context, features []string, areas []wire.Area) ([]switches.Record, error) {
	return records(ctx, b.tx, features, areas)
}

// records reads the changes of some features in some areas.
func records(ctx context.Context, tx pgx.Tx, features []string, areas []wire.Area) ([]switches.Record, error) {
	rows, err := tx.Query(ctx, changesOf, features, texts(areas))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (switches.Record, error) {
		var found switches.Record
		var area, state, first, second, reason, warning, evidence string
		err := row.Scan(&found.Feature, &area, &state, &found.Version, &found.Changed.Time, &first, &second,
			&reason, &found.Kept.Sealed, &found.Jurisdictions, &warning, &found.Evidence.Sequence, &evidence)
		found.Area, found.State = wire.Area(area), switches.State(state)
		found.ChangedBy, found.ConfirmedBy = wire.Pseudonym(first), wire.Pseudonym(second)
		found.Kept.Hash, found.WarningHash = wire.Hash(reason), wire.Hash(warning)
		found.Evidence.Hash = wire.Hash(evidence)
		return found, err
	})
}

// texts returns the areas in the form the database takes.
func texts(areas []wire.Area) []string {
	names := make([]string, len(areas))
	for index, area := range areas {
		names[index] = string(area)
	}
	return names
}
