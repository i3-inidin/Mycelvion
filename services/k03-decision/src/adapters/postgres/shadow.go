// The versions in shadow mode and the reports about them (K03 LLD 5.2).

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

const (
	inShadow = columns + "content" + tables + "state = 'shadow' ORDER BY area, set_name"

	observe = "INSERT INTO shadow (set_name, number, since) VALUES ($1, $2, $3)"
	// compared also lets one instance at a time write to a report.
	compared = `UPDATE shadow SET compared = compared + $3, skipped = skipped + $4
WHERE set_name = $1 AND number = $2`
	changed = `INSERT INTO shadow_change (set_name, number, allowed, action, rule, count)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (set_name, number, allowed, action, rule) DO UPDATE SET count = shadow_change.count + $6`

	lastShadow = `SELECT area, number, since, compared, skipped FROM shadow JOIN policy_set ON name = set_name
WHERE set_name = $1 ORDER BY since DESC, number DESC LIMIT 1`
	changes = "SELECT allowed, action, rule, count FROM shadow_change WHERE set_name = $1 AND number = $2"
)

// InShadow implements shadow.Store.
func (p *Policies) InShadow(ctx context.Context) ([]lifecycle.Version, error) {
	return p.read(ctx, inShadow)
}

// Count implements shadow.Store.
func (p *Policies) Count(ctx context.Context, set string, number int, comparison decision.Comparison) error {
	return p.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, compared, set, number, comparison.Compared, comparison.Skipped)
		if err != nil {
			return err
		}
		for change, count := range comparison.Changed {
			_, err := tx.Exec(ctx, changed, set, number, change.Allowed, change.Action, change.Rule, count)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// Report implements lifecycle.Store.
func (p *Policies) Report(ctx context.Context, set string) (*lifecycle.Report, error) {
	var found *lifecycle.Report
	err := p.store.Read(ctx, func(tx pgx.Tx) error {
		report := lifecycle.Report{Comparison: decision.Comparison{Changed: map[decision.Change]int{}}}
		var since time.Time
		err := tx.QueryRow(ctx, lastShadow, set).Scan(
			&report.Area, &report.Number, &since, &report.Compared, &report.Skipped)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		report.Since = wire.At(since)
		rows, err := tx.Query(ctx, changes, set, report.Number)
		if err != nil {
			return err
		}
		var change decision.Change
		var count int
		_, err = pgx.ForEachRow(rows, []any{&change.Allowed, &change.Action, &change.Rule, &count}, func() error {
			report.Changed[change] = count
			return nil
		})
		if err != nil {
			return fmt.Errorf("report about version %d of %s: %w", report.Number, set, err)
		}
		found = &report
		return nil
	})
	return found, err
}
