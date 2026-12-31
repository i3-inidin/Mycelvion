// Revalidations and the cases of incidents in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// The statements about revalidations.
const (
	revalidationColumns = "id, admission, entry, version, incident, state, begun, test_run"
	// known are the revalidations with their state.
	known = ` FROM (SELECT id, admission, entry, version, incident, begun, test_run,
  CASE WHEN ended THEN 'ended' ELSE 'cases_pending' END AS state FROM revalidation) AS known
`
	revalidationByID = "SELECT " + revalidationColumns + known + "WHERE id = $1"

	revalidationsOf = "SELECT " + revalidationColumns + known + `
WHERE entry = ANY ($1::text[]) AND ($2::text = '' OR state = $2) AND id > $3::text COLLATE "C"
ORDER BY id LIMIT $4`

	beginRevalidation = `INSERT INTO revalidation (id, admission, entry, version, incident, begun)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (admission, incident) DO NOTHING`

	endRevalidations = "UPDATE revalidation SET ended = true WHERE admission = $1"

	casesOfIncident = "SELECT content FROM incident_case WHERE entry = $1 AND incident = $2 ORDER BY id"
)

// revalidationOf reads a revalidation from its row.
func revalidationOf(row pgx.CollectableRow) (revalidations.Revalidation, error) {
	var found revalidations.Revalidation
	var begun time.Time
	err := row.Scan(&found.ID, &found.Admission, &found.Entry, &found.Version, &found.Incident, &found.State,
		&begun, &found.Run)
	found.Begun = wire.At(begun)
	return found, err
}

// caseOf reads a case from its row.
func caseOf(row pgx.CollectableRow) (suites.Case, error) {
	var text []byte
	var found suites.Case
	if err := row.Scan(&text); err != nil {
		return suites.Case{}, err
	}
	if err := json.Unmarshal(text, &found); err != nil {
		return suites.Case{}, fmt.Errorf("case of an incident: %w", err)
	}
	return found, nil
}

// Begin implements revalidations.Records.
func (b *Builder) Begin(ctx context.Context, begun revalidations.Revalidation) error {
	return b.inTurn(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, beginRevalidation, string(begun.ID), string(begun.Admission), string(begun.Entry),
			begun.Version, string(begun.Incident), begun.Begun.Time)
		return err
	})
}

// End implements revalidations.Records.
func (b *Builder) End(ctx context.Context, admission wire.ID) error {
	return b.inTurn(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, endRevalidations, string(admission))
		return err
	})
}

// Revalidation implements revalidations.Records.
func (b *Builder) Revalidation(ctx context.Context, id wire.ID) (*revalidations.Revalidation, error) {
	var found *revalidations.Revalidation
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, revalidationOf, revalidationByID, string(id))
		return err
	})
	return found, err
}

// Revalidations implements revalidations.Records.
func (b *Builder) Revalidations(
	ctx context.Context, of []wire.ID, wanted revalidations.Filter,
) ([]revalidations.Revalidation, error) {
	var found []revalidations.Revalidation
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, revalidationOf, revalidationsOf, texts(of), string(wanted.State),
			string(wanted.After), wanted.Limit)
		return err
	})
	return found, err
}

// CasesOf implements revalidations.Records.
func (b *Builder) CasesOf(ctx context.Context, entry, incident wire.ID) ([]suites.Case, error) {
	var found []suites.Case
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, caseOf, casesOfIncident, string(entry), string(incident))
		return err
	})
	return found, err
}
