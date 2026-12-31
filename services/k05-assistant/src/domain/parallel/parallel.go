// Package parallel does several things at the same time that are only of use together.
package parallel

import (
	"context"
	"sync"
)

// Each calls work for every index below count, at most so many at a time. The first error ends the
// others and is returned.
func Each(ctx context.Context, count, most int, work func(ctx context.Context, index int) error) error {
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	var group sync.WaitGroup
	places := make(chan struct{}, most)
	var once sync.Once
	var first error
	for index := range count {
		places <- struct{}{}
		group.Go(func() {
			defer func() { <-places }()
			err := ctx.Err()
			if err == nil {
				err = work(ctx, index)
			}
			if err != nil {
				once.Do(func() {
					first = err
					end(err)
				})
			}
		})
	}
	group.Wait()
	return first
}
