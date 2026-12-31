// What has to wait until K17 knows what its database lacks (K17 LLD 3.6).

package postgres

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
)

const (
	// lastComparison also says since when the server runs. Another server that has taken over, or one that started
	// again on an older copy of its files, has another time there.
	lastComparison = "SELECT until, pg_postmaster_start_time() FROM chain_comparison"
	lacksHolds     = "SELECT EXISTS (SELECT FROM loss WHERE kind = $1 AND NOT handled)"
)

// compared is what the database says about the last comparison.
type compared struct {
	// until is when it began, or nil before the first one.
	until *time.Time
	// server is since when the server of the database runs.
	server time.Time
}

// readCompared returns the row of a statement that begins with lastComparison.
func readCompared(ctx context.Context, tx pgx.Tx, statement string) (found compared, err error) {
	err = tx.QueryRow(ctx, statement).Scan(&found.until, &found.server)
	return found, err
}

// canLack says whether the database can lack something that it had at an earlier look: it was put back from a backup,
// or its server is another one, which may not have got the last changes.
func (c compared) canLack(earlier compared) bool {
	isOlder := earlier.until != nil && (c.until == nil || c.until.Before(*earlier.until))
	return isOlder || !c.server.Equal(earlier.server)
}

// Comparison knows whether the database was compared with the evidence chain since the unit has started. Everything
// that erases, or lets others erase, asks it in its own transaction, so that the answer is about the same database.
type Comparison struct {
	first chan struct{}
	once  sync.Once

	mu sync.Mutex
	// last is what the database had after the last comparison; its time is nil before the first one.
	last compared
}

// NewComparison returns the state of a unit that has not compared anything yet.
func NewComparison() *Comparison { return &Comparison{first: make(chan struct{})} }

// First is closed when the first comparison since the start is over.
func (c *Comparison) First() <-chan struct{} { return c.first }

// finished remembers a comparison that the database has now.
func (c *Comparison) finished(now compared) {
	c.mu.Lock()
	c.last = now
	c.mu.Unlock()
	c.once.Do(func() { close(c.first) })
}

// check returns losses.ErrNotCompared unless this database was compared, on the server that it has now.
func (c *Comparison) check(ctx context.Context, tx pgx.Tx) error {
	// The unit's time first: another one that is stored in between is later, never earlier.
	c.mu.Lock()
	last := c.last
	c.mu.Unlock()
	now, err := readCompared(ctx, tx, lastComparison)
	if err != nil {
		return err
	}
	if last.until == nil || now.canLack(last) {
		return losses.ErrNotCompared
	}
	return nil
}

// checkHolds does the same, and returns losses.ErrHolds if the database lacks a legal hold. It is for what would
// otherwise conclude that no hold keeps the data of a person.
func (c *Comparison) checkHolds(ctx context.Context, tx pgx.Tx) error {
	if err := c.check(ctx, tx); err != nil {
		return err
	}
	lacking := false
	if err := tx.QueryRow(ctx, lacksHolds, losses.LegalHold).Scan(&lacking); err != nil {
		return err
	}
	if lacking {
		return losses.ErrHolds
	}
	return nil
}
