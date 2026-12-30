// The patrol: reading the whole log again and again beside writer and readers (K13 LLD 3.3). Only what is
// read is compared with the tree, so without it a changed entry would be found when somebody needs it.

package chain

import (
	"context"
	"time"
)

const (
	// patrolPause is the time between two sections, patrolInterval that between the starts of two rounds.
	patrolPause    = 100 * time.Millisecond
	patrolInterval = time.Hour
)

// Patrol compares every confirmed entry with the tree and the index, one section after the other, until
// the context ends.
func (c *Chain) Patrol(ctx context.Context) error {
	for rest := patrolPause; c.wait(ctx, rest); {
		began, size, next := time.Now(), c.Head().Size, uint64(0)
		for next < size {
			part := Section{next, min(size-next, sectionSize)}
			rest = retryPause
			if c.passes(ctx, part) {
				next, rest = next+part.Count, patrolPause
			}
			if !c.wait(ctx, rest) {
				return nil
			}
		}
		took := time.Since(began)
		c.log.Info("every entry is what was confirmed", "entries", size, "ms", took.Milliseconds())
		rest = max(patrolInterval-took, patrolPause)
	}
	return nil
}

// wait rests, and then as long as no entries are taken, because the writer looks at the reason itself. It
// returns false when the context has ended.
func (c *Chain) wait(ctx context.Context, rest time.Duration) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(rest):
		}
		if c.Ready() == nil {
			return true
		}
		rest = retryPause
	}
}

// passes reports whether a section is what was confirmed. The writer hears of a contradiction and halts.
// What cannot be read proves nothing. It stays a fault until somebody has repaired it, and the patrol goes
// no further.
func (c *Chain) passes(ctx context.Context, part Section) bool {
	ctx, cancel := context.WithTimeout(ctx, stepLimit)
	defer cancel()
	err := c.inspect(ctx, part)
	if err != nil {
		err = c.trouble(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fault = err
	return err == nil
}

// Fault returns what keeps the patrol from going on, or nil.
func (c *Chain) Fault() error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.fault
}
