// When the directory is compared with the IDMs, and what came out of it (K02 LLD 6.3).

package postgres

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/reconcile"
)

// soon is when a comparison is due again after one that failed.
const soon = time.Minute

const (
	// A comparison is due as well when it lies further ahead than the interval allows, because the
	// interval was longer when its time was set. The minute is for instances that ask at the same moment.
	claimComparison = `INSERT INTO comparison (issuer, due) VALUES ($1, clock_timestamp() + make_interval(secs => $2))
ON CONFLICT (issuer) DO UPDATE SET due = excluded.due
WHERE comparison.due <= clock_timestamp() OR comparison.due > excluded.due + interval '1 minute'`

	finishComparison = `UPDATE comparison SET failed = $2, notice = $3,
  due = CASE WHEN $2 THEN clock_timestamp() + make_interval(secs => $4) ELSE due END,
  compared = CASE WHEN $2 THEN compared ELSE clock_timestamp() END
WHERE issuer = $1`

	peoplePresent = "SELECT subject, source FROM person " + present
	groupsHeld    = `SELECT group_id FROM missing_group
WHERE issuer = $1 AND since > clock_timestamp() - make_interval(secs => $2)`
	tellMissing = "UPDATE missing_group SET told = true WHERE issuer = $1 AND NOT told"
)

// Comparisons is the ledger of the comparisons. It implements reconcile.Ledger.
type Comparisons struct {
	store   *store.Store
	journal *journal.Journal

	mu sync.Mutex
	// open are the issuers whose comparison this instance has not finished.
	open map[string]bool
}

// NewComparisons returns the ledger in a database. When the unit ends in the middle of a comparison, it
// is due at once, so that another instance makes it.
func NewComparisons(database *store.Store, records *journal.Journal) *Comparisons {
	made := &Comparisons{store: database, journal: records, open: map[string]bool{}}
	database.Last(made.giveBack)
	return made
}

// Claim implements reconcile.Ledger.
func (c *Comparisons) Claim(
	ctx context.Context, connection reconcile.Connection,
) (mine bool, last reconcile.Last, err error) {
	err = c.store.Write(ctx, func(tx pgx.Tx) error {
		moved, err := tx.Exec(ctx, claimComparison, connection.Issuer, connection.Interval.Seconds())
		if err != nil {
			return err
		}
		mine = moved.RowsAffected() > 0
		var compared *time.Time
		err = tx.QueryRow(ctx, "SELECT compared, failed, notice FROM comparison WHERE issuer = $1", connection.Issuer).
			Scan(&compared, &last.Failed, &last.Notice)
		if compared != nil {
			last.Compared = *compared
		}
		return err
	})
	if err != nil {
		return false, reconcile.Last{}, err
	}
	if mine {
		c.mark(connection.Issuer, true)
	}
	return mine, last, nil
}

// Present implements reconcile.Ledger.
func (c *Comparisons) Present(
	ctx context.Context, issuer string,
) (found map[string]directory.Source, now time.Time, err error) {
	found = map[string]directory.Source{}
	err = c.store.Read(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, peoplePresent, issuer)
		if err != nil {
			return err
		}
		var subject string
		var source directory.Source
		_, err = pgx.ForEachRow(rows, []any{&subject, &source}, func() error {
			found[subject] = source
			return nil
		})
		return err
	})
	return found, now, err
}

// Missing implements reconcile.Ledger.
func (c *Comparisons) Missing(
	ctx context.Context, issuer string, groups []string, grace time.Duration,
) (held []string, err error) {
	err = c.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM missing_group WHERE issuer = $1 AND group_id <> ALL ($2)",
			issuer, list(groups))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO missing_group (issuer, group_id)
SELECT $1, unnest($2::text[]) ON CONFLICT (issuer, group_id) DO NOTHING`, issuer, list(groups))
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, groupsHeld, issuer, grace.Seconds())
		if err != nil {
			return err
		}
		held, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return held, err
}

// Settle implements reconcile.Ledger. That K13 takes no entries is a notice of the journal, which also
// stops the changes when it lasts.
func (c *Comparisons) Settle(ctx context.Context) {
	_ = c.journal.CatchUp(ctx)
}

// Finish implements reconcile.Ledger. The finding that a group is missing goes to the other components with
// the first comparison that is recorded without the group, and never again while it is missing.
func (c *Comparisons) Finish(ctx context.Context, connection reconcile.Connection, result reconcile.Result) error {
	err := c.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, finishComparison, connection.Issuer, result.Failed, result.Notice, soon.Seconds())
		if err != nil || !result.Recorded {
			return err
		}
		record := journal.OfComparison(connection, result)
		if result.MissingGroup {
			news, err := tx.Exec(ctx, tellMissing, connection.Issuer)
			if err != nil {
				return err
			}
			if news.RowsAffected() > 0 {
				record.Events = append(record.Events, journal.MissingGroup(connection))
			}
		}
		return c.journal.Put(ctx, tx, record)
	})
	if err == nil {
		c.mark(connection.Issuer, false)
	}
	return err
}

// mark keeps whether this instance has a comparison that is not finished.
func (c *Comparisons) mark(issuer string, open bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if open {
		c.open[issuer] = true
	} else {
		delete(c.open, issuer)
	}
}

// giveBack makes everything due that this instance has not finished.
func (c *Comparisons) giveBack(ctx context.Context) error {
	c.mu.Lock()
	issuers := slices.Collect(maps.Keys(c.open))
	c.mu.Unlock()
	if len(issuers) == 0 {
		return nil
	}
	return c.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE comparison SET due = clock_timestamp() WHERE issuer = ANY ($1)", issuers)
		return err
	})
}
