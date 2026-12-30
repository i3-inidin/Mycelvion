// What tests need to see from inside the package.

package keys

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
)

// NewCacheAt returns a cache with a clock of the test.
func NewCacheAt(now func() time.Time, fetch func(ctx context.Context) (jose.KeySet, error)) *Cache {
	cache := NewCache(fetch)
	cache.now = now
	return cache
}

// Expire makes a data key as old as a key may get.
func (k *DataKey) Expire() { k.until = time.Now() }
