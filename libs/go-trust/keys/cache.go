// How long a published key set may be used (K02 LLD 4.3): it is read again after a minute, and five
// minutes after it was read it is not used any more. A signature by a key that it does not have is a reason
// to read it earlier.

package keys

import (
	"context"
	"errors"
	"fmt"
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
	// lookPause is the time between two looks for unknown keys. Anybody can invent the name of a key, and that
	// must not cause a request each time. Whoever comes in between waits, and one look then serves them all. The
	// pause is short, because two can follow each other, at a component and at K02, and a decision of K03 has only
	// two seconds for everything.
	lookPause = 100 * time.Millisecond
)

// Cache keeps one key set.
type Cache struct {
	fetch func(ctx context.Context) (jose.KeySet, error)
	now   func() time.Time

	// turn belongs to whoever reads the key set or waits to do so. Only they hold it for long, so nobody whose
	// key is in the set waits for somebody whose key is not.
	turn chan struct{}

	// mu guards what follows.
	mu  sync.Mutex
	set jose.KeySet
	// read is when the last successful attempt began, begun when the last one did, and tried when that ended.
	read    time.Time
	begun   time.Time
	tried   time.Time
	failure error
}

// NewCache returns an empty cache that reads the key set with fetch when it is needed.
func NewCache(fetch func(ctx context.Context) (jose.KeySet, error)) *Cache {
	return &Cache{fetch: fetch, now: time.Now, turn: make(chan struct{}, 1)}
}

// Check implements jose.Keys: it runs a check with the key set, and once more with a newer one when the key is
// unknown. For the pause between two such looks see KeySetSince.
func (c *Cache) Check(ctx context.Context, check func(jose.KeySet) error) error {
	begun := c.now()
	set, err := c.KeySet(ctx)
	if err == nil {
		if err = check(set); !errors.Is(err, jose.ErrUnknownKey) {
			return err
		}
		set, err = c.KeySetSince(ctx, begun)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", jose.ErrNoKeys, err)
	}
	return check(set)
}

// KeySet returns the key set, or the error of reading it when none is valid. The set is read for
// everybody who waits for it, so the end of one call does not end the reading. While somebody reads it, the others
// go on with the one that is there.
func (c *Cache) KeySet(ctx context.Context) (jose.KeySet, error) {
	if set, isNew := c.held(refreshAfter, time.Time{}); isNew {
		return set, nil
	}
	select {
	case c.turn <- struct{}{}:
	default:
		if set, isValid := c.held(validFor, time.Time{}); isValid {
			return set, nil
		}
		if err := c.take(ctx); err != nil {
			return jose.KeySet{}, err
		}
	}
	defer c.pass()
	if set, isNew := c.held(refreshAfter, time.Time{}); isNew {
		return set, nil
	}
	err := c.renew(ctx)
	if set, isValid := c.held(validFor, time.Time{}); isValid {
		return set, nil
	}
	return jose.KeySet{}, err
}

// KeySetSince returns the key set as it was at a time or later, or the error of reading it. It is for a
// signature by a key that KeySet does not have: the key can be newer than the set. When the key is missing
// here as well, it does not count. A set that is too old for KeySet is read again in any case.
//
// All callers together cause ten looks in a second at most, one after the other, whatever they ask for. A call takes
// at most a tenth of a second longer than the looks that it waits for.
func (c *Cache) KeySetSince(ctx context.Context, since time.Time) (jose.KeySet, error) {
	if set, isNew := c.held(validFor, since); isNew {
		return set, nil
	}
	if err := c.take(ctx); err != nil {
		return jose.KeySet{}, err
	}
	defer c.pass()
	if set, isNew := c.held(validFor, since); isNew {
		return set, nil
	}
	if err := c.failed(); err != nil {
		return jose.KeySet{}, err
	}
	if err := c.rest(ctx); err != nil {
		return jose.KeySet{}, err
	}
	if err := c.renew(ctx); err != nil {
		return jose.KeySet{}, err
	}
	set, _ := c.held(validFor, since)
	return set, nil
}

// held returns the key set, and whether it was read less than an age ago and not before a time.
func (c *Cache) held(age time.Duration, since time.Time) (jose.KeySet, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.set, !c.read.IsZero() && c.now().Sub(c.read) < age && !c.read.Before(since)
}

// failed returns the error of the last attempt when that was just now.
func (c *Cache) failed() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now().Sub(c.tried) < retryPause {
		return c.failure
	}
	return nil
}

// take waits for the turn to read the key set. Whoever gets it has to pass it on.
func (c *Cache) take(ctx context.Context) error {
	select {
	case c.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for verification keys: %w", context.Cause(ctx))
	}
}

// pass gives the turn to the next one.
func (c *Cache) pass() { <-c.turn }

// rest waits until the next look for an unknown key may begin. The caller has the turn.
func (c *Cache) rest(ctx context.Context) error {
	c.mu.Lock()
	left := lookPause - c.now().Sub(c.begun)
	c.mu.Unlock()
	if left <= 0 {
		return nil
	}
	select {
	case <-time.After(left):
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for newer verification keys: %w", context.Cause(ctx))
	}
}

// renew reads the key set, unless that has just failed. The caller has the turn.
func (c *Cache) renew(ctx context.Context) error {
	if err := c.failed(); err != nil {
		return err
	}
	begun := c.now()
	c.mu.Lock()
	c.begun = begun
	c.mu.Unlock()
	set, err := c.fetch(context.WithoutCancel(ctx))
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failure, c.tried = err, c.now(); err != nil {
		return err
	}
	c.set, c.read = set, begun
	return nil
}
