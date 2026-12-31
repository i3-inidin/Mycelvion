// What the check of the components and the end of admissions look up.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

const (
	// At most two admissions of a subject are in force in an area: that of the area's own entry and that of
	// the installation's. When there is none, the newest other one says what has become of it.
	matches = `SELECT entry.id, entry.area, entry.risk_class, admission.id, major, minor, patch, admission.state,
  origin, hash, limits, valid_until
FROM entry JOIN admission ON admission.entry = entry.id JOIN version USING (entry, major, minor, patch)
WHERE entry.kind = $1 AND entry.subject = $2 AND entry.area IN ($3, 'installation') AND admission.area = $3
  AND ($4::integer IS NULL OR (major, minor, patch) = ($4, $5, $6))
ORDER BY admission.state IN ('admitted', 'suspended', 'revalidation') DESC, admission.id DESC LIMIT 3`

	overdue = `SELECT id FROM admission
WHERE state IN ('proposed', 'admitted', 'suspended', 'revalidation') AND valid_until < $1
ORDER BY valid_until, id LIMIT $2`
)

// matchOf reads a match from its row.
func matchOf(row pgx.CollectableRow) (registry.Match, error) {
	var found registry.Match
	var number registry.Number
	var limits string
	var until time.Time
	err := row.Scan(&found.Entry, &found.Area, &found.Risk, &found.Admission, &number.Major, &number.Minor,
		&number.Patch, &found.State, &found.Origin, &found.Hash, &limits, &until)
	if err != nil {
		return registry.Match{}, err
	}
	found.Number, found.Until = &number, registry.DayOf(until)
	if err := json.Unmarshal([]byte(limits), &found.Limits); err != nil {
		return registry.Match{}, fmt.Errorf("limits of admission %s: %w", found.Admission, err)
	}
	return found, nil
}

// Matches implements registry.Records.
func (r *Registry) Matches(ctx context.Context, asked registry.Question) ([]registry.Match, error) {
	var major, minor, patch *int
	if asked.Number != nil {
		major, minor, patch = &asked.Number.Major, &asked.Number.Minor, &asked.Number.Patch
	}
	var found []registry.Match
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, matchOf, matches, string(asked.Kind), asked.Subject, string(asked.Area),
			major, minor, patch)
		return err
	})
	return found, err
}

// Overdue implements registry.Records.
func (r *Registry) Overdue(ctx context.Context, today registry.Day, limit int) ([]wire.ID, error) {
	var found []wire.ID
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, pgx.RowTo[wire.ID], overdue, today.String(), limit)
		return err
	})
	return found, err
}
