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
	// retryPause keeps many calls from asking a service that has just not answered.
	retryPause = 2 * time.Second
)

// Cache keeps one key set.
type Cache struct {
	fetch func(ctx context.Context) (jose.KeySet, error)
	now   func() time.Time

	mu      sync.Mutex
	set     jose.KeySet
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
	now := c.now()
	known := !c.read.IsZero()
	if known && now.Sub(c.read) < refreshAfter {
		return c.set, nil
	}
	if c.failure == nil || now.Sub(c.tried) >= retryPause {
		c.tried = now
		set, err := c.fetch(context.WithoutCancel(ctx))
		if c.failure = err; err == nil {
			c.set, c.read = set, now
			return set, nil
		}
	}
	if known && now.Sub(c.read) < validFor {
		return c.set, nil
	}
	return jose.KeySet{}, c.failure
}
