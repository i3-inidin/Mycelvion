// Revalidations and the cases of incidents in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// The statements about revalidations.
const (
	revalidationColumns = "id, admission, entry, version, incident, state, begun, test_run"
	// known are the revalidations with their state. It follows from the last run.
	known = ` FROM (SELECT id, admission, entry, version, incident, begun, test_run,
  CASE WHEN ended THEN 'ended' ELSE coalesce((
    SELECT CASE state WHEN 'review' THEN 'running' WHEN 'aborted' THEN 'cases_pending' ELSE state END
    FROM test_run WHERE test_run.id = revalidation.test_run
  ), 'cases_pending') END AS state FROM revalidation) AS known
`
	revalidationByID = "SELECT " + revalidationColumns + known + "WHERE id = $1"

	revalidationsOf = "SELECT " + revalidationColumns + known + `
WHERE entry = ANY ($1::text[]) AND ($2::text = '' OR state = $2) AND id > $3::text COLLATE "C"
ORDER BY id LIMIT $4`

	earlierWithoutCases = "SELECT EXISTS (SELECT 1" + known + `
  WHERE admission = $1 AND id < $2::text COLLATE "C" AND state = 'cases_pending')`

	// The statements after a lock see what the change before this one has done.
	lockRevalidation  = "SELECT FROM revalidation WHERE id = $1 FOR UPDATE"
	lockRevalidations = "SELECT FROM revalidation WHERE admission = $1 FOR UPDATE"

	beginRevalidation = `INSERT INTO revalidation (id, admission, entry, version, incident, begun)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (admission, incident) DO NOTHING`

	saveTests = "UPDATE revalidation SET test_run = $2 WHERE id = $1"

	// endRuns and then endRevalidations leave alone what has a verdict.
	endRuns = `UPDATE test_run SET state = 'aborted', ended = now()
WHERE state IN ('running', 'review') AND id IN (SELECT revalidation.test_run FROM revalidation WHERE admission = $1)`
	endRevalidations = `UPDATE revalidation SET ended = true WHERE admission = $1 AND NOT EXISTS (
  SELECT 1 FROM test_run WHERE test_run.id = revalidation.test_run AND state IN ('passed', 'failed'))`

	incidentCases       = "SELECT content FROM incident_case WHERE entry = $1 ORDER BY id"
	deleteIncidentCases = "DELETE FROM incident_case WHERE entry = $1 AND incident = $2"
	addIncidentCase     = `INSERT INTO incident_case (entry, id, incident, content, confirmed)
VALUES ($1, $2, $3, $4, now())`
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

// casesOf returns the cases of the incidents of an entry.
func casesOf(ctx context.Context, tx pgx.Tx, entry wire.ID) ([]suites.Case, error) {
	return all(ctx, tx, func(row pgx.CollectableRow) (suites.Case, error) {
		var text []byte
		var found suites.Case
		if err := row.Scan(&text); err != nil {
			return suites.Case{}, err
		}
		if err := json.Unmarshal(text, &found); err != nil {
			return suites.Case{}, fmt.Errorf("case of an incident: %w", err)
		}
		return found, nil
	}, incidentCases, string(entry))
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
		for _, statement := range []string{lockRevalidations, endRuns, endRevalidations} {
			if _, err := tx.Exec(ctx, statement, string(admission)); err != nil {
				return err
			}
		}
		return nil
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

// IncidentCases implements drafts.Records and revalidations.Records.
func (b *Builder) IncidentCases(ctx context.Context, entry wire.ID) ([]suites.Case, error) {
	var found []suites.Case
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = casesOf(ctx, tx, entry)
		return err
	})
	return found, err
}

// IncidentCases implements drafts.Book.
func (b *book) IncidentCases(ctx context.Context, entry wire.ID) ([]suites.Case, error) {
	return casesOf(ctx, b.tx, entry)
}

// Revalidation implements revalidations.Book.
func (b *book) Revalidation(ctx context.Context, id wire.ID) (*revalidations.Revalidation, error) {
	if _, err := b.tx.Exec(ctx, lockRevalidation, string(id)); err != nil {
		return nil, err
	}
	return one(ctx, b.tx, revalidationOf, revalidationByID, string(id))
}

// Earlier implements revalidations.Book.
func (b *book) Earlier(ctx context.Context, than revalidations.Revalidation) (waits bool, err error) {
	err = b.tx.QueryRow(ctx, earlierWithoutCases, string(than.Admission), string(than.ID)).Scan(&waits)
	return waits, err
}

// SaveIncidentCases implements revalidations.Book.
func (b *book) SaveIncidentCases(ctx context.Context, of revalidations.Revalidation, cases []suites.Case) error {
	if _, err := b.tx.Exec(ctx, deleteIncidentCases, string(of.Entry), string(of.Incident)); err != nil {
		return err
	}
	for index := range cases {
		content, err := written(&cases[index])
		if err != nil {
			return err
		}
		_, err = b.tx.Exec(ctx, addIncidentCase, string(of.Entry), cases[index].ID, string(of.Incident), content)
		if store.Repeats(err, "incident_case_pkey") {
			return refusal.New(refusal.InvalidCase, "case "+cases[index].ID+": the ID exists twice among the incidents")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// SaveTests implements revalidations.Book.
func (b *book) SaveTests(ctx context.Context, id, run wire.ID) error {
	_, err := b.tx.Exec(ctx, saveTests, string(id), string(run))
	return err
}
