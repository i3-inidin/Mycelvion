// How long a published key set may be used (K02 LLD 4.3): it is read again after a minute, and five
// minutes after it was read it is not used any more.

package keys

import (
	"context"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

const (
	refreshAfter = time.Minute
	validFor     = 5 * time.Minute
	// retryPause keeps many calls from asking a service that has just not answered. It begins when the attempt
	// has ended, because one without any answer takes longer than the pause.
	retryPause = 2 * time.Second
)

// Cache keeps one key set.
type Cache struct {
	fetch func(ctx context.Context) (jose.KeySet, error)
	now   func() time.Time

	mu  sync.Mutex
	set jose.KeySet
	// read is when the last successful attempt began, tried when the last one ended.
	read    time.Time
	tried   time.Time
	failure error
}

// NewCache returns an empty cache that reads the key set with fetch when it is needed.
func NewCache(fetch func(ctx context.Context) (jose.KeySet, error)) *Cache {
	return &Cache{fetch: fetch, now: time.Now}
}

// KeySet returns the key set, or the error of reading it when none is valid. The set is read for
// everybody who waits for it, so the end of one call does not end the reading.
func (c *Cache) KeySet(ctx context.Context) (jose.KeySet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.isYounger(refreshAfter) {
		return c.set, nil
	}
	if err := c.renew(ctx); err != nil && !c.isYounger(validFor) {
		return jose.KeySet{}, err
	}
	return c.set, nil
}

// KeySetSince returns the key set as it was at a time or later, or the error of reading it. It is for a
// signature by a key that KeySet does not have: the key can be newer than the set. When the key is missing
// here as well, it does not count. A set that is too old for KeySet is read again in any case.
func (c *Cache) KeySetSince(ctx context.Context, since time.Time) (jose.KeySet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.read.Before(since) || !c.isYounger(validFor) {
		if err := c.renew(ctx); err != nil {
			return jose.KeySet{}, err
		}
	}
	return c.set, nil
}

// isYounger reports whether there is a key set that was read less than an age ago. The caller has the lock.
func (c *Cache) isYounger(age time.Duration) bool {
	return !c.read.IsZero() && c.now().Sub(c.read) < age
}

// renew reads the key set, unless that has just failed. The caller has the lock.
func (c *Cache) renew(ctx context.Context) error {
	begun := c.now()
	if c.failure != nil && begun.Sub(c.tried) < retryPause {
		return c.failure
	}
	set, err := c.fetch(context.WithoutCancel(ctx))
	if c.failure, c.tried = err, c.now(); err != nil {
		return err
	}
	c.set, c.read = set, begun
	return nil
}
